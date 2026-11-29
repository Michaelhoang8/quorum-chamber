# Provenance and licences

All configuration commands and failure workloads are authored **fictional fixtures**. No employer repository, customer traffic, production metrics, credentials or private data is used. The application itself generates the retained RPC effects, log/snapshot state and timing observations during local execution.

## Dependencies

| Component | Pinned version | Licence / source |
| --- | --- | --- |
| HashiCorp Raft | 1.8.0 | [MPL-2.0](licenses/raft-v1.8.0-LICENSE.txt), [primary API/source](https://pkg.go.dev/github.com/hashicorp/raft@v1.8.0) |
| HashiCorp raft-boltdb/v2 | 2.4.2 | [MPL-2.0](licenses/v2-v2.4.2-LICENSE.txt), [primary API/source](https://pkg.go.dev/github.com/hashicorp/raft-boltdb/v2@v2.4.2) |
| bbolt controller store | 1.4.1 | [MIT](licenses/bbolt-v1.4.1-LICENSE.txt), [primary API/source](https://pkg.go.dev/go.etcd.io/bbolt@v1.4.1) |
| Go toolchain | 1.27.4 | [Official distribution](https://go.dev/dl/); reused project-owned Windows executable, fingerprinted in [tool-provenance.json](tool-provenance.json) |

Consensus/storage dependencies are unmodified. `go.mod` and `go.sum` pin their transitive module versions/checksums; `go mod verify` passed locally. The retained executable fingerprint identifies the existing toolchain; this project did not re-download its release archive. This repository's original code is MIT-licensed separately.

Spline Sans and Fragment Mono are bundled from pinned Google Fonts commits with exact source URLs, SHA-256 and publisher OFL files in [font provenance](../web/fonts/provenance.json). Fonts load locally, without third-party browser requests. Exact publisher licence bytes are preserved.

## Protocol and job references

- Diego Ongaro and John Ousterhout, [In Search of an Understandable Consensus Algorithm](https://raft.github.io/raft.pdf), extended paper. The implementation uses HashiCorp's library rather than independently claiming to reproduce every paper feature.
- Leslie Lamport, [Paxos Made Simple](https://lamport.org/pubs/paxos-simple.pdf), background for the separately retained original model.
- [Cockroach Labs official role](https://www.cockroachlabs.com/careers/job/?gh_jid=8328236), verified live through its employer ATS on 29 November 2026. [Exact metadata and hash](job-source.json). Staff/8+ years and Toronto location are explicit; its API update timestamp is not called a publication date.

The role guides a bounded learning project. No employer endorsement, employment history, CockroachDB/Pebble implementation, cloud deployment or production operations is implied. Actual browser evidence, automated process experiments and historical simulator captures are labeled separately.
