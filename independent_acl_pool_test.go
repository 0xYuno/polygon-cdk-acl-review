// Independent test, not part of the upstream 0xPolygon/cdk-erigon repository.
//
// Question: does the cdk-erigon access list actually stop transactions at the
// transaction pool, and what exactly do its two policies (sendTx, deploy) cover?
//
// The upstream TestIsActionAllowed checks the policy lookup function. This file goes
// through the pool's public entry point, AddLocalTxs, with a real ACL database, and
// changes the list while the same pool instance keeps running.
package txpool

import (
	"context"
	"fmt"
	"testing"

	"github.com/erigontech/erigon-lib/common"
	"github.com/erigontech/erigon-lib/common/datadir"
	"github.com/erigontech/erigon-lib/common/u256"
	"github.com/erigontech/erigon-lib/gointerfaces"
	"github.com/erigontech/erigon-lib/gointerfaces/remote"
	"github.com/erigontech/erigon-lib/kv"
	"github.com/erigontech/erigon-lib/kv/kvcache"
	"github.com/erigontech/erigon-lib/kv/memdb"
	"github.com/erigontech/erigon-lib/kv/temporal/temporaltest"
	"github.com/erigontech/erigon-lib/txpool/txpoolcfg"
	"github.com/erigontech/erigon-lib/types"
	"github.com/erigontech/erigon/eth/ethconfig"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"
)

type aclHarness struct {
	t     *testing.T
	pool  *TxPool
	tx    kv.RwTx
	acl   kv.RwDB
	nonce map[common.Address]uint64
	seq   byte
}

func newACLHarness(t *testing.T, accounts ...common.Address) *aclHarness {
	ctx := context.Background()
	ch := make(chan types.Announcements, 100)
	_, coreDB, _ := temporaltest.NewTestDB(t, datadir.New(t.TempDir()))
	t.Cleanup(coreDB.Close)
	db := memdb.NewTestPoolDB(t)
	aclDB := newTestACLDB(t, "")
	t.Cleanup(aclDB.Close)

	pool, err := New(ch, coreDB, txpoolcfg.DefaultConfig, kvcache.New(kvcache.DefaultCoherentConfig),
		*u256.N1, nil, nil, nil, nil, nil, nil, nil, &ethconfig.Defaults, aclDB, nil)
	require.NoError(t, err)

	change := &remote.StateChangeBatch{
		PendingBlockBaseFee: 200000,
		BlockGasLimit:       1000000,
		ChangeBatch:         []*remote.StateChange{{BlockHeight: 0, BlockHash: gointerfaces.ConvertHashToH256([32]byte{})}},
	}
	for _, a := range accounts {
		v := make([]byte, types.EncodeSenderLengthForStorage(0, *uint256.NewInt(18 * common.Ether)))
		types.EncodeSender(0, *uint256.NewInt(18 * common.Ether), v)
		change.ChangeBatch[0].Changes = append(change.ChangeBatch[0].Changes, &remote.AccountChange{
			Action: remote.Action_UPSERT, Address: gointerfaces.ConvertAddressToH160(a), Data: v,
		})
	}
	tx, err := db.BeginRw(ctx)
	require.NoError(t, err)
	t.Cleanup(tx.Rollback)
	require.NoError(t, pool.OnNewBlock(ctx, change, types.TxSlots{}, types.TxSlots{}, tx))

	return &aclHarness{t: t, pool: pool, tx: tx, acl: aclDB, nonce: map[common.Address]uint64{}}
}

// submit sends one transaction to the pool and returns the pool's verdict.
func (h *aclHarness) submit(who string, from common.Address, creation bool) DiscardReason {
	h.seq++
	slot := &types.TxSlot{
		Tip: *uint256.NewInt(300000), FeeCap: *uint256.NewInt(300000),
		Gas: 100000, Nonce: h.nonce[from], Creation: creation,
	}
	slot.IDHash[0] = h.seq
	var slots types.TxSlots
	slots.Append(slot, from[:], true)
	reasons, err := h.pool.AddLocalTxs(context.Background(), slots, h.tx)
	require.NoError(h.t, err)
	require.Len(h.t, reasons, 1)
	if reasons[0] == Success {
		h.nonce[from]++
	}
	kind := "call/transfer"
	if creation {
		kind = "deploy"
	}
	h.t.Log(fmt.Sprintf("%-8s %-14s -> %s", who, kind, reasons[0]))
	return reasons[0]
}

var (
	alice = common.HexToAddress("0xa11ce00000000000000000000000000000000001")
	bob   = common.HexToAddress("0xb0b0000000000000000000000000000000000002")
)

func TestIndependentACLDisabledAllowsEveryone(t *testing.T) {
	h := newACLHarness(t, alice)
	require.Equal(t, Success, h.submit("alice", alice, false))
	require.Equal(t, Success, h.submit("alice", alice, true))
}

func TestIndependentACLAllowlistSendAndDeployAreSeparate(t *testing.T) {
	ctx := context.Background()
	h := newACLHarness(t, alice, bob)
	require.NoError(t, SetMode(ctx, h.acl, AllowlistMode))

	require.Equal(t, SenderDisallowedSendTx, h.submit("alice", alice, false))
	require.Equal(t, SenderDisallowedDeploy, h.submit("alice", alice, true))

	require.NoError(t, AddPolicy(ctx, h.acl, "allowlist", alice, SendTx))
	require.Equal(t, Success, h.submit("alice", alice, false))
	require.Equal(t, SenderDisallowedDeploy, h.submit("alice", alice, true))

	require.NoError(t, AddPolicy(ctx, h.acl, "allowlist", bob, Deploy))
	require.Equal(t, SenderDisallowedSendTx, h.submit("bob", bob, false))
	require.Equal(t, Success, h.submit("bob", bob, true))
}

func TestIndependentACLAllowlistRemovalAppliesToNextTransaction(t *testing.T) {
	ctx := context.Background()
	h := newACLHarness(t, alice)
	require.NoError(t, SetMode(ctx, h.acl, AllowlistMode))
	require.NoError(t, AddPolicy(ctx, h.acl, "allowlist", alice, SendTx))
	require.Equal(t, Success, h.submit("alice", alice, false))

	require.NoError(t, RemovePolicy(ctx, h.acl, "allowlist", alice, SendTx))
	require.Equal(t, SenderDisallowedSendTx, h.submit("alice", alice, false))
}

func TestIndependentACLBlocklist(t *testing.T) {
	ctx := context.Background()
	h := newACLHarness(t, alice, bob)
	require.NoError(t, SetMode(ctx, h.acl, BlocklistMode))
	require.NoError(t, AddPolicy(ctx, h.acl, "blocklist", bob, SendTx))

	require.Equal(t, Success, h.submit("alice", alice, false))
	require.Equal(t, SenderDisallowedSendTx, h.submit("bob", bob, false))
	// Blocking sendTx does not block deployment.
	require.Equal(t, Success, h.submit("bob", bob, true))
}
