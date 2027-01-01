# LifeOS Finance development record

> Historical implementation notes. For current native clients, supported services and upgrades use the [LifeOS handbook](docs/index.html) and [upgrade guide](docs/upgrade.md). The web portal handles sign-in and downloads only.

## What is available locally

| Area | Go and PostgreSQL | React and Flutter |
| --- | --- | --- |
| Identity | Existing LifeOS members, sessions and invitations. A permanent initialization marker closes setup across member loss. Removing a member pauses schedules, including certificate payouts. | Finance navigation, Settings, Apps and sign-out. No additional application appears in the launcher. |
| Accounts | Savings, cash, banks, mobile wallets, manual assets and negative liabilities. Opening dates and currencies are protected by retained activity. A debt limit also applies to dated legacy spending and imports. | Provider, display order, opening date, credit limit and archive controls. Archived accounts retain history and can be restored. |
| Transactions | Member-scoped idempotency, deterministic account locks, per-currency balanced postings, linked reversals, immutable audit rows and legacy projections. | Journal supports splits, adjustments, fee and refund reporting, subcategories, tags and reversal. Existing editable Activity remains available. Posted entries cannot be edited through it. |
| Budgets | Monthly category limits with optional positive or signed carryover and dated FX conversion. The server filters transactions by owner and visibility before aggregating. | Month selection, threshold warnings, remaining amounts and incomplete FX notices. |
| Files | Original bytes, SHA-256 checksum, revision history, receipt review, owner-scoped duplicate detection, mapped CSV preview and stale-check rejection. | Rotate, straighten and crop the scan copy. Review totals and items before saving. Confirm replacements of shared files. |
| Recurring payments | Versioned exceptions and future amounts use the schedule time zone. Skips, pauses and overrides advance with the cursor in the same database transaction. | Select one of the next 240 dates, change or skip a payment, or change future amounts. Configure in-app reminders. Editing the entire rule keeps any compatible one-time change. |
| Pricing | Permanent versions of authorized stock, metal buy/sell and FX observations. Watchlists are independent of holdings. Source and ingestion times are distinct. Manual household FX overrides have a separate history. | Venue search, watching, inclusive ranges, line and authentic OHLC views, inspection, history and CSV. Only the owner can import a price file. |
| Historical value | Daily snapshots with immutable revisions, ledger event IDs and historical quote versions. Current access still governs historical reads. Missing values are excluded explicitly. | Select recorded or corrected net worth. Convert historical chart closes to household currency and inspect omitted dates. |

## Migration and rollback

Use a private test database. The normal migration runs `schema.sql`, `markets.sql`, `journal.sql`, `accounts.sql`, the receipt, certificate, equity, snapshot, security, profile and other additive migrations listed in `migrate` inside a single PostgreSQL transaction held under an advisory lock. The Docker build includes these sources. The initial migration captures the existing quote cache, dated rate batch, current overrides and entries once. It does not fabricate missing observations. The initial FX override time means first recorded by LifeOS. The history start is the earliest reliable account reconstruction, even if an imported price series covers earlier dates.

Before a production promotion, restore a consistent encrypted backup in isolation, including documents, auth records, signed-release metadata and all Finance tables. Compare per-member totals, visible IDs, document checksums and sign-in against the source. Repeat startup and compare again. A populated synthetic schema test is useful for migration regression checks. It is not evidence of production backup recovery.

The previous app can read the legacy projections. Old-client writes to immutable journal projections are rejected by database guards. A reversal retires the associated compatibility projection and leaves the original posting, reversal and ledger versions intact. Older clients see a refund as incoming cash. The updated clients use the journal classification to offset spending and keep adjustments separate from income. Roll back client and application binaries only after checking compatibility. Preserve the additive tables, triggers and new writes. Never reset the installation marker or drop history as a rollback shortcut.

The daily worker commits one closed calendar day at a time. Changed transactions and price observations move the rebuild cursor back. Historical views use the original account terms and the access currently allowed to the requester. Recorded mode includes information known by the requested instant. Corrected mode also reflects retroactive cash edits, reversals and revised prices for observations through that instant. A later market price cannot reprice an earlier date. The API recomputes permissions before reporting a matching snapshot revision. Stored event identifiers for private balance inputs remain internal.

## Sources and coverage

A personal watch can cause a background refresh under the existing feed budget. A watch, holding and public price source are separate concepts. Removing a watch or account never prunes the price series. The FX orientation is household units per one foreign unit. Metal prices are EGP per gram for the selected purity. The buy side is used for valuation. Prices are indicative and may be delayed. FX automatic observations currently use the successful retrieval instant. Confirm each provider's retention terms before connecting a live feed to the new archive.

For manual history, use **Markets → Import CSV** and supply the real provider name. One session per row, maximum 5,000 rows. Use `date,close` or `date,open,high,low,close,volume` with an ISO date, plain positive decimal prices and optional nonnegative integer volume. Preview before confirming. Keep the source name and basis stable across corrections. Importing the same values again does not add a row. A changed value appends a linked revision. Imported daily prices are household reference data. They do not replace saved manual prices in the current holdings editor.

The headline is the latest raw observation, while the chart favors an explicitly imported session close on overlapping days. Previous-session change uses the chart's close. Daily imports specify no intraday trade time. Weekly and monthly OHLC require a single source and actual bars for all retained constituents. Volume is absent if any constituent lacks it. Multi-day periods are conservatively marked partial because this version does not certify holiday coverage. Price-only observations never generate high and low prices.

## Local checks

Set `LEDGER_TEST_DATABASE_URL` to an isolated PostgreSQL URL. The Go integration suites create separate random schemas. Leave `LEDGER_TEST_MARKETS` unset for offline tests. Run `go test -count=1 ./...`, `go vet ./...` and `gofmt -l` on the Go sources. Run `flutter analyze` and `flutter test` under `mobile`. For a local API session use the existing setup described in README with `LEDGER_FX_DISABLED=1` and `LEDGER_STOCKS_DISABLED=1` on the Go process to keep providers offline.

## Finance 1.2 operations

- Funding a certificate posts the principal and subsequent interest, compounding, renewal or redemption. Stock purchases, FIFO sales, splits, dividends and reversals retain event history and cash movements. Metal valuations distinguish reference, acquisition and resale amounts. Reports separate cash flows, FX and price changes.
- Use a stable, high-entropy LIFEOS_SECURITY_KEY. Existing installations without one derive the key from DATABASE_URL. Preserve the original seed securely before rotating credentials. Changing it without migrating the encrypted material makes existing PIN verifiers, authenticator secrets and queued verification messages unusable.
- Keep LEDGER_ARCHIVE_VENUES empty for latest-only sources. Enable US, EGX or METALS individually only with permission. Imported series and earlier retained history are preserved. FX history uses Frankfurter unless LEDGER_FX_DISABLED or LEDGER_FX_HISTORY_DISABLED is set to 1. Configure exceptional sessions with LEDGER_EXCHANGE_SESSIONS. Calendar coverage can be incomplete.
- For an authorized daily feed configure LEDGER_BACKFILL_ARCHIVE=1, LEDGER_BACKFILL_MARKETS, LEDGER_BACKFILL_URL, LEDGER_BACKFILL_TOKEN, LEDGER_BACKFILL_SOURCE and the daily limit. See API.md. The default deployment has no bulk stock or metal feed.
- Eligible private journal drafts can queue offline in My view. An already uploaded receipt travels as its ID, revision and checksum inside the encrypted draft. The image stays on the server. If the reference changes, posting pauses. Check Activity before discarding or re-entering the draft. Reading a saved scan and uploading documents require a connection. An interrupted private receipt can be saved locally. Reconnect under the same signed-in session and device before the access lease expires. Alerts and reminders appear inside the app. Some specialized labels still use English.
- Run node ci/rehearse.mjs with the pinned SSH host alias, age executable, SSH identity and private backup folder as separate arguments. Protect the identity and encrypted archive separately. This checks a restored copy and the preceding image. Signing continuity, device upgrades and live activation have separate release checks.

## Release restore check

The release check creates two empty databases in the disposable PostgreSQL container. It uses the candidate image's `migration-sql` command to initialize a synthetic household, archives it with pg_dump and restores it with pg_restore. The check compares the aggregate SHA-256 fingerprint after restoration and after each of two further applications of the migration plan. Any mismatch blocks the release.

The fingerprint covers household and account state, sessions, ledger history and prices, member permissions, app records, research indexes, private file parts and media tables. It excludes empty tables so additive schema changes can succeed. The check is sensitive to intentional changes to stored rows, including new defaults written into old records. Review these migrations and confirm the expected changes separately before deployment. This check covers database rows. Operational recovery also requires a separate backup and rehearsal of server keys, release metadata and external volumes.

The encrypted rehearsal in `ci/rehearse.mjs` requires Go in addition to SSH and age. Run it from the repository root. It reads the migration plan from the same code that starts the server, verifies the encrypted archive digest and performs the migration in an isolated database. The existing host memory and database size limits still apply.
## Finance guide

Choose Finance guide in the Finance sidebar, header or More menu. The web route is `#help`. The guide stays available when amounts are hidden, and linked pages use normal Finance permissions and privacy checks. It covers accounts, posting and corrections, receipts, budgeting, recurring payments, reporting and shared records. Household administration is in LifeOS settings.

## Interrupted scans

With offline storage enabled in My view, select **Scan receipt**. If the connection fails when reading a scan, the original file and scan settings are encrypted on this device. Open **Documents → Receipts on this device** and choose **Read receipt** after reconnecting. The server checks for a previous upload with the same key. Confirm the scanned details before posting any expense.

LifeOS removes the local scan after verifying the uploaded checksum. **Discard** removes only the local copy. If the server says the file was already changed or removed, check your documents and activity before discarding. A saved scan requires the same session and a current access lease. Signing out or disabling offline storage clears it. A file captured outside LifeOS may have its own copy on your device.

## Private drafts

When offline storage is enabled, open My view → Journal → New private draft. Save and revise entries on this device while the current access lease is valid. Drafts are stored separately from pending submissions and excluded from balances. Closing the editor without saving keeps the previous copy. Signing out or turning off offline storage clears local drafts.

Only the Post confirmation moves a draft into the submission queue. Editing or approving consumes the previous draft ID atomically, so an editor left open in another tab cannot also approve it. Once approved, the request uses one idempotency key for retries. Reconnecting does not approve a draft. A changed account or receipt blocks submission. Check Activity before discarding any approved request after a lost response.

## Recovering a pending entry

Open My view → Journal. **Move to drafts** pauses retries on this device. Use **Edit draft** to correct a private entry, then choose **Post** and confirm. Each save replaces the local version and keeps the same server submission key. On Android, approved entries retry while Finance is in the foreground, after 30 seconds, then one, two and five minutes between attempts. An expired session, changed account or replaced receipt prevents posting. On the web the queue can resume when the browser comes online.

**Check posting** uses the active member and device to compare the submission with the journal. It never creates or updates a transaction. No result yet means a request could still be in flight. Retry from that entry to keep its original key. If an earlier version posted, the server rejects a different amount or other changed details under that key. You can keep the local copy for comparison or discard it. Correct a posted transaction by reversing it in the journal. Discarding a local copy cannot cancel a request already sent.

## Private budget and goal changes

While My view is unlocked and offline storage is enabled, you can save a new private budget or goal or edit one you already own. If the connection fails, Journal shows the pending change on that device. Plans stay out of confirmed totals until the server saves them. Choose **Sync now** to retry and **Check save** to look up a missing reply. Both reuse the original save key.

If a plan changed on another device, choose **Review plan changes** to compare the two versions. **Use my version** replaces all fields of the private plan after confirmation. This creates a new request against the exact revision you reviewed. If it changes again, the new request stays pending. **Discard** removes only the pending copy. Shared changes, deletion and privacy changes require a live connection. Sign-out or setting offline storage to zero clears pending changes on the device. Opening a fresh session still requires a connection.

## Hide amounts while switching apps

On Overview, choose the eye button to hide amounts. On Android the choice stays with the signed-in member during this app session, including switches to another LifeOS app, household view, Finance shortcuts and PIN rechecks. Opening a detailed Finance page requires **Show amounts**. The web client remembers the setting in the current browser tab. Signing out of Android or ending the app process clears the display choice.

Names and dates can remain visible on Overview. To restrict access to Finance, use a PIN in Settings. Hiding amounts is a display preference.

## Private recurring payment changes

In My view, open a private recurring income or expense. Change or skip the next payment or restore it. The payment calendar also supports one-time and future changes for selected dates. Opening the calendar needs a connection. If the connection drops during a save and offline storage is enabled, the device can keep one pending change per schedule. Shared and credit-blocked schedules still need the live server.

A pending change is unconfirmed. **The original payment can still post.** Reconnect before the next due date. Use Journal → Pending changes to sync or check a missing reply. The server remembers a successful request even when the reply was lost. Checking a save never posts an entry.

The server checks the owner, private schedule, revision, account, currency and upcoming date under the same lock as recurring postings. If the account changed, another edit won, or the schedule advanced, the request cannot move to another payment. Check the latest calendar and Activity before discarding an unconfirmed request. Submit a new change only for the intended date.

## Private account changes

In My view with offline storage enabled, save a new private account or edit one of your private accounts while the current access lease is still valid. If the request loses its connection, Journal → Pending changes keeps the save on this device. It includes the account type and currency, opening balance, date, provider, payment method, display order, credit limit and note. A new account becomes available for transactions when the server confirms it.

Use **Sync now** to retry with the original key. **Check save** looks up a missing reply. If you see **Review account changes**, compare the latest version and the one on this device. **Use my version** proposes replacing all the editable fields of that exact private revision. Another intervening edit stops the change again. Account archives, permission changes and shared accounts still require a connection. Existing history and credit checks still apply. If the account is no longer available, check Accounts before discarding the pending copy.

Pending changes stay out of balances. Signing out or disabling offline storage removes them. Once a save is pending, retry that request instead of creating a second account with the same name.
