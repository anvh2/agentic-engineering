# Context retrieval baseline

Pinned to `06e910ff7b9c79805f6acf9474a9376fd445cfda`. Two offline runs agreed on all 30 query ranks, read counts, and byte totals. The [JSON record](context-benchmark-baseline.json) contains the first run, including the per-query ranks. A rank of 0 means the relevant section was absent from the search results.

| Scenario | Relevant in top 5 | Whole documents read | Markdown bytes read | Prompt bytes |
|---|---:|---:|---:|---:|
| New feature | 5 / 6 | 7 | 3,252 | 5,821 |
| Enhancement | 4 / 6 | 10 | 3,744 | 8,236 |
| Bug | 3 / 6 | 3 | 2,094 | 3,466 |
| Review | 4 / 6 | 4 | 2,658 | 4,372 |
| Resume | 4 / 6 | 4 | 2,121 | 3,808 |
| **Total** | **20 / 30 (66.7%)** | **28** | **13,869** | **25,703** |

From `app/` at the pinned checkout, with the benchmark files present, run `env GOPROXY=off go run -p 1 ./tests/contextbench`. The runner checks HEAD and application changes before measuring and again before emitting JSON. The fixture and [relevance labels](../../../app/tests/contextbench/testdata/queries.json) were written before the first run.

The runner calls the production store's `Documents` and `Document` methods used by the CLI. It keeps the store's recency order and reads the latest whole Markdown body for each of the first five matches. Every returned body counts once per read, even when another query reads it again. A result gets credit when the labelled section belongs to the returned document revision. The JSON also counts eligible latest bodies for the SQLite substring scan, matched bodies loaded into Go for snippets, and all revision bodies loaded by `Document`. These are logical Markdown byte counts. Prompt bytes are the UTF-8 size of a synthetic JSON transcript containing the query, every search summary, and the selected Markdown bodies.

On Darwin arm64 with Go 1.26.12, 100 timed passes gave median/p95 search latency of 112/207 µs and median/p95 search-plus-get latency of 234/432 µs, including transcript encoding. Search p95 on the second run was 195 µs. The first run used an estimated 1.70 busy Go CPU-seconds, allocated 282,305,360 Go heap bytes cumulatively, and reached 5,820,624 sampled Go heap object bytes. These memory counters describe Go heap usage.

The baseline missed the 90% top-five target and returned six unrequested draft matches. Five queries are labelled only on accepted outcomes in the fixture (`BU-06`, `RV-04`, `RV-05`, `RE-04`, and `RE-05`). The old search retrieves project documents, so its top-five ceiling is 25 of 30 queries (83.3%). Store project isolation returned zero foreign-project matches, and search p95 met the 100 ms target. The table establishes the reference for the later 50% read-byte reduction.

The fixture creates two local Git repositories in a temporary workspace. Each has a deterministic initial commit on `main` and a linked worktree on `fixture/courier`. The replacement relationship is fixture metadata pending schema support. Tool schema size, turn budget, index size and timings, freshness, worktree isolation, token savings, duplicate implementation, and native acceptance are unmeasured here.
