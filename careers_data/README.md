# Careers 2.5.1 implementation and verification

Two career tracks share a research and corporate simulation workspace. The coverage and limits of each exercise are recorded below. No live accounts or Academy packages are needed for the calculations below.

## Reproduce the case

* In Careers, start Project Meridian. Open an assignment, read its example, follow the work-file shortcut and submit a rationale with the review answers. An incorrect answer should show feedback, a hint reduces first-pass XP, and repeating a passed assignment must award zero additional XP. Try skipping from Foundations straight to Leadership. Verify that the server refuses the submission. The 36 assignments contain 110 questions. The note is a work sample. It does not get an automated judgment score.
* Open Financial records on web. For FrostBridge, September 2025, search for insurance. FB-2025-09-0686 represents EGP 24m in nonrecurring proceeds. FY2025 turnover is EGP 3,600m. Compare sales with receipts, then check payables and closing inventory. The year CSV is in thousands. The display is in millions. FrostBridge and NileHarvest are fictional. The histories are deterministic teaching schedules expanded into journal entries. They do not represent audited accounts or real customer activity.
* At 10 times unadjusted earnings of EGP 540m, enterprise value is 5,400m. Initial dollar borrowing is USD 18m at EGP 50, plus 190m of local debt less 200m of cash. The resulting equity bridge gives 4,510m. Change spot to 60, preview, apply, undo, export a scenario and reimport the workbook. The resulting share value for a full sale at 60 is 4,330m. Excel support is bounded to the model template and a separate formula grid. The Meridian importer reads supported assumptions. The separate grid imports XLSX, audits cached values, follows cross-sheet references and flags unsupported calculations.
* After deducting 24m and 12m of nonrecurring income and lease normalization respectively, 504m remains. Input 60m of catch-up maintenance. Under the default forecast the first year produces 224.1m of free cash flow and a standalone enterprise value of about 1,865.33m. The exercise deliberately leaves a large gap between multiple and DCF estimates. Inspect the terminal assumptions before signing. See [NYU valuation notes](https://pages.stern.nyu.edu/~adamodar/pdfiles/acf2E/Chap12.pdf) for the reinvestment framework.
* Sign or decline a committee offer and try an alternative. On web, choose Closing accounts. Starting with a 4,510m provisional price, a 50% resolution of the disputed advance yields 4,239m. The EGP 271m reduction comprises 16m cash shortfall, 15m local debt, 180m dollar remeasurement, 42m working capital and 18m of disputed advance. Treasury is separate. This is an alternative completion contract. With the full customer loss and 65% variable expenses saved, sales fall to 2,592m, EBITDA falls to 187.2m and modeled debt capacity is 561.6m.
* Manage the buyout on web. Change fees, leverage and the selling multiple. Under unchanged terms equity funding before fees is 4,050m. Reducing commitments to 3,500m should prevent submission. The LP model uses one asset and an annual cash sweep. It has no GP catch-up and no recycling. Net IRR solves for the rate at which compounded calls equal the net exit distribution. See [ILPA terminology](https://ilpa.org/resources-tools/private-equity-101/private-equity-glossary/).
* In Quant Lab run the EUR/USD trend from 2015 through 2025, a 50-observation window and two basis points per unit of turnover. The fixed sample returns −2.0113% after trading costs versus −2.4329% for a passive price change. Compare Python results, inspect trades and change one input. The passive benchmark is frictionless. These are simplified reference-rate exercises without interest carry, executable bid/ask data or real brokerage orders.
* In Python, run all, inspect the plot, interrupt a long calculation, export and reopen the .ipynb. A first run needs network access for Pyodide and packages. The notebook worker is separate from LifeOS credentials, has no native filesystem bridge and does not execute code in the Go server. Never run untrusted notebooks. Imported output is discarded. The Windows and Android execution pane is temporary. Persist changes from the notebook editor.

## Workflow status

| # | Where to start | Scope and boundaries |
|---|---|---|
| 1 | Time machine | Checkpoints expose prior ECB observations and a curated calendar. Minute replay accepts a tape or one of four [Bitcoin sessions](../tools/careers-data/NOTICE.md). Other independent research sessions have access to the entire public dataset. |
| 2 | Replication | Compare time-series momentum with the paper and import a published factor. The seven FX proxies are a teaching example. The contract study checks and uses separately supplied daily excess returns across 58 instruments. It requires documented currency mappings. |
| 3 | Exchange | Seeded order flow, matching and event ledger with comparison. Execution is simulated. |
| 4 | Strategy research | Trial diagnostics, walk-forward testing, failures, overlap and holdout history. |
| 5 | Research registry | Input, runtime, data and engine identifiers. Results require corresponding source versions. |
| 6 | Real transaction | Duckhorn filing reconstruction with decision-gated retrospective. |
| 7 | Forensic diligence | Correct the acquisition model against supporting records and investigate suspected errors. |
| 8 | Negotiation | Two members with private mandates exchange terms and deliberately shared text exhibits. |
| 9 | Committee defense | Customer concentration shock, cash flow, bid, covenant and evidence checks. Feedback scores structured answers and retains the rationale for review. |
| 10 | Audit trail | Follow Meridian price, DCF, cash flow and operating inputs to simulated journals. Presentation sources include ranges, Python excerpts and simulations. No general interpreter for arbitrary imported models. |
| 11 | Treasury | Shared model, currency shocks, hedges, simulated paths and reproducible draws. |
| 12 | After closing | Follow outcomes and compare decisions against prior assumptions. |
| 13 | Strategy research | Capacity scenarios and modeled costs. No broker execution. |
| 14 | Strategy builder | Ranked currency basket, periodic weighting and editable notebook. |
| 15 | Stress tests | Portfolio and transaction sensitivity within parameter bounds. |
| 16 | Incubator | Six frozen paper portfolios per profile, up to 720 fixings each. First observation after launch, 45-minute server checks, catch-up after outages, hypothetical fills and long-EUR benchmark. Calendar gaps include holidays. |
| 17 | Math studio | Interactive equations and plots in Careers and relevant Academy lessons on web, Android and Windows. |
| 18 | Deal inbox | Concurrent mandates with deadlines and evolving evidence. |
| 19 | Mandates | Staged data requests and time-dependent disclosures. |
| 20 | Deal documents | Linked economic terms and explicit English figure and clause checks. Learners still review meaning and ambiguity. |
| 21 | Closing accounts | Completion bridge, disputed items, protection and settlement. |
| 22 | Private markets | Annual three-company fund with escrow, cash conversion, distributions, expansion, exit costs and net MIRR. |
| 23 | Model versions | Freeze assumptions and sheets. Decompose changes using one-driver effects and an interaction residual. |
| 24 | Presentations | Linked working slides and fixed snapshots, native PDF and PPTX exports. |
| 25 | Skill matrix | Recent 300 attempts, repeat errors, assisted work and delayed recall. Optional summary in Academy. Placement adds private applications, interviews, counteroffers, transfers and an evidence-based CV. |
| 26 | Simulated economy | Branching 320-company economy, securities, funding, operating results and macro shocks. All company and price events are fictional. |

The lab workspace on Android and Windows runs the same code as the web work files, packaged locally without LifeOS credentials. After editing a lab, run `node scripts/careers-native.mjs` from web, stage the updated mobile asset and exercise both clients. Access goes through the active Careers session. The user must explicitly export files.

## Source register and compatibility

The embedded fixture contains 6,913 shared observation dates for USD, GBP, CHF, JPY, AUD, CAD and SEK per EUR between 1999-01-04 and 2025-12-31. Rebuild it with `node tools/careers-rates.mjs path/to/eurofxref-hist.csv` using the unzipped [ECB historical reference rates](https://www.ecb.europa.eu/stats/policy_and_exchange_rates/euro_reference_exchange_rates/html/index.en.html). Check any source revisions before changing a published sample. The real deal exercise references the [Duckhorn merger proxy](https://www.sec.gov/Archives/edgar/data/1835256/000119312524268428/d852182ddefm14a.htm).

The [v1 archive](../tools/careers-data/NOTICE.md) adds selected BTC/USD candles, FX fixings and Treasury rates. Counts of observations include repeated dates across series. Planned research downloads from Kenneth French, AQR, Open Source Asset Pricing, Damodaran, VIX and BIS await series-level licensing and coverage checks. The FRED/ALFRED, World Bank, CBE and SEC APIs need release-time validation before use. Nasdaq ITCH, EGID, Alpaca options, Bybit and Binance require separate access and rights checks. There is no silent substitute for unavailable licensed data. The research links and GitHub discovery lists in the planning register are not activated connectors. The [benchmark](../tools/careers-data/README.md) compares DuckDB and QuestDB on sample rows. It does not measure continuous tick ingestion. Existing Markets and Forecasts are reachable while migration remains unverified.

## Verification

* Run Go tests with a disposable PostgreSQL test database. Check the workspace under a different member and a PIN lock and verify stale versions conflict. Never use a live database for integration tests.
* Run `npm run build:lab` and `npm test` in web. The Node tests include rate calculations, leakage, capacity, annual and monthly statement reconciliation, closing adjustments and LP cash flows. Compare the generated Jupyter file with an independent Python process. The native HTML execution surface can be checked in Chromium, which does not replace a Windows WebView2 or Android device run.
* Run `flutter analyze` and `flutter test` in mobile, including the 90-file offline case. The opt-in Windows stream test needs a test MP3 and the release libmpv binary. Check the reader with text plus a failed PDF and a PDF-only lesson. Windows offline storage keeps saved materials until removal, subject to account access. Whole-program synchronization across arbitrary linked dependencies is still open.
* Verify the two host scripts, worker image and actual speech playback before shipping. See [deployment steps](../deployment/README.md) and [narration controls](../narration/README.md). Browser preparation needs an open reader and awake device. Native preparation can resume after reopening the panel. Do not promise unattended overnight completion or exact cross-device cursor sync for every content type.
