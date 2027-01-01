# Historical exercise warehouse

[NOTICE.md](NOTICE.md) covers rights, units and coverage. [manifest.json](manifest.json) identifies exact release inputs. All code here uses Python 3.12 and DuckDB 1.4.4. Run from the repository root. The Work Lab exercises use local data.

## Read the release

```sh
uv run --python 3.12 --with duckdb==1.4.4 python backend/tools/careers-data/warehouse.py btc-2025-04-07 --start 2025-04-07T00:00:00Z --asof 2025-04-07T00:05:00Z --columns observed available_at value volume
```

The query verifies the Parquet file, projects recognized columns and filters by dataset, start and availability before returning records. Times are UTC. Rows are ordered by availability. Maximum excerpt size is 50,000 rows. To avoid spoilers, do not expose the full warehouse in an active blind exercise. The standalone catalog is for open research. The Time machine applies separate replay boundaries.

## Refresh and provenance

```sh
uv run --python 3.12 --with duckdb==1.4.4 python backend/tools/careers-data/snapshot.py /path/to/source-cache
```

The acquisition script reads a caller-selected cache or downloads each missing source. The script writes the compact `catalogSnapshot.json` to the supplied source cache for independent review. Keep this file outside the repository and client bundles. GitHub ranges are pinned to a commit. The standing ECB and Treasury links can change. An unmatched hash stops a normal rebuild. The released Parquet file remains independently accessible even after a provider revision.

For a reviewed update, create a fresh input directory, check provider rights and coverage again, then append `--new-version v2` using an unused alphanumeric name. Keep the preceding Parquet version. Compare affected periods and hash changes in version control. Source files and ingestion metadata are distinct from observation dates. v1 includes observations with no documented individual release time. Never infer availability from the download date.

## Verification and optional infrastructure benchmark

```sh
uv run --python 3.12 --with duckdb==1.4.4 python backend/tools/careers-data/test_warehouse.py
uv run --python 3.12 --with duckdb==1.4.4 --with psutil python backend/tools/careers-data/benchmark.py
```

For a separate disposable QuestDB instance on loopback port 8812, configure the benchmark environment with `QDB_USER` and `QDB_PASSWORD`. Include `--with psycopg[binary]` before `python` and append `--questdb --questdb-pid PID --questdb-root PATH` after the script. Use a dedicated scratch database and the actual server process and data directory. The script creates fresh, randomly named tables and removes only those it created. No service starts during application deployment.

It compares identical rows through ingest, a five-year fixing chart, a full minute session, a notebook aggregate and a backward availability join of bars to currency fixings. It checks exact output hashes across concurrent requests and both engines. It reports first query and concurrent warm median latency, sampled peak RSS and directory growth. First-query latency includes an already populated OS cache and does not represent a cold machine. DuckDB RSS includes the Python process, while optional QuestDB RSS measures its server. Treat these as operational clues rather than a controlled capacity comparison. Sub-second tick and quote benchmarks require a separate licensed feed. No live order path is included.

## Research links

See [the source manifest](manifest.json) and [the accompanying notices](NOTICE.md) for coverage and attribution. An external link grants no rights to a feed or to redistribution. Preserve attribution and conversion assumptions on export.
