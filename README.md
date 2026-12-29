# Polygon CDK: what do the access lists control?

Source and documentation review, 29 December 2026.

**Status of the test in `test/`: written, NOT yet run.** Nothing below comes from running it.
Run the workflow in the Actions tab to get the first result.

## Sources read
- `0xPolygon/cdk-erigon` at `080a7c37b3e1006730477437a91f037db07e01bb` (`zk/txpool/policy.go`, `acl.go`, `pool.go`, `cmd/acl/README.md`)
- `0xPolygon/cdk-besu` at `a928a08bad0b8508a2504f1e4ffd74f4b1a68026` (`03-besu-network.md`, `07-consortium-configuration.md`)
- https://docs.polygon.technology/chain-development/cdk/privacy

## From the cdk-erigon source
1. The access list has two policies, `sendTx` and `deploy`. A contract-creating transaction is checked against `deploy`, every other transaction against `sendTx`.
2. Modes are `disabled`, `allowlist` and `blocklist`. With no mode set, everything is allowed.
3. In the code read, the check is called from the transaction pool (`validateTx`).
4. This list has no per-contract, per-method, read or SSO rules.

## From the CDK Besu runbook
CDK Besu uses Besu local permissioning. The runbook states that the allowlist is checked when a
transaction enters a node's pool and when that node builds a block, not when it imports another
validator's block: "The allowlist is local policy rather than a consensus rule."

## From the privacy page
SSO-gated RPC, restricted explorers, sequencer admission policies and contract-level roles are
listed as operator-configurable surfaces, "some" needing extra implementation by the operator or
the rollup-as-a-service partner.

## Limits
- No chain was run. CDK Besu was not deployed.
- cdk-opgeth, a JSON ACL file path (`zk/acl`) beyond its existence, and partner or commercial RPC gateways were not reviewed.
- Method-level or role-based controls may exist in components not reviewed here.
