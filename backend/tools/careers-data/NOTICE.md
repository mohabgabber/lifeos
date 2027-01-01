# Careers historical exercise data

The v1 snapshot contains observations from three sources. The data terms below apply separately to each source. LifeOS is an independent educational tool. The source providers have not endorsed it. [Manifest](manifest.json) records input URLs, ranged byte offsets, retrieval time, SHA-256 checksums, series identifiers and counts. The Parquet file and compact `catalogSnapshot.json` contain the same normalized data. The compact file stays in the source cache selected by the operator and is excluded from the application.

## Bitstamp candles

Bitstamp BTC/USD minute data, github.com/ff137/bitstamp-btcusd-minute-data

The [archive](https://github.com/ff137/bitstamp-btcusd-minute-data/tree/ac496cb5b69be060c43a38f6336570c2dd87d1ad) licenses the [post-January 7, 2025 API updates](https://github.com/ff137/bitstamp-btcusd-minute-data/blob/ac496cb5b69be060c43a38f6336570c2dd87d1ad/DATA_LICENSE) used here under [Creative Commons Attribution 4.0 International](https://creativecommons.org/licenses/by/4.0/). Preserve credit, license and change descriptions when sharing. No older Kaggle-derived data were included.

We selected April 7 and October 1, 9 and 10, 2025. Each bar covers one minute beginning at the UTC timestamp, priced in USD with BTC volume. The last session starts at 01:00 UTC to exclude a zero-volume interval at 00:21. No prices were interpolated. The import rejects missing or repeated minutes within each excerpt, nonpositive volume, inconsistent prices and intervals flagged in the source sidecar. Prices and volume are numeric with normalized decimal representation. The application exports ISO timestamps and assumes a completed bar becomes usable at the next minute. This is a classroom convention, without known real-world delivery delays or historical vintages.

## Euro reference rates

Source © European Central Bank, Frankfurt am Main, Germany. Original publications are available free from the [ECB](https://www.ecb.europa.eu/stats/policy_and_exchange_rates/euro_reference_exchange_rates/html/index.en.html). See the [reproduction conditions](https://www.ecb.europa.eu/services/using-our-site/disclaimer/html/index.en.html). LifeOS selects 2007–2025, USD, GBP, JPY and CHF, reverses row order, omits unavailable observations and normalizes numeric representation. Values remain units per EUR. The daily reference rates are informational. They cannot establish executable prices or intraday fills.

## US Treasury yields

Source [US Department of the Treasury](https://home.treasury.gov/resource-center/data-chart-center/interest-rates/TextView?type=daily_treasury_yield_curve). These are public federal series from the agency's published par yield curve. See [17 USC $105](https://www.copyright.gov/title17/92chap1.html#105). The snapshot selects 2-, 10- and 30-year annual percentage yields in 2025, reverses observation order, uses ISO dates and normalizes numeric representation. Prices and total returns cannot be inferred from yield changes alone.

## Dates, gaps and history

For daily series the observation date is a calendar label. UTC midnight the following day is the conservative exercise cutoff. Missing dates stay absent. The snapshot cannot distinguish every closure from a missing publication. These reference series are outside corporate action and equity listing calendars. These excerpts record a retrieved version only. They are unsuitable for claims about unrevised historical availability, comprehensive exchange coverage or tick-level execution.
