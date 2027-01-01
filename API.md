# LifeOS HTTP API

[OpenAPI contract](contracts/openapi/finance.yaml) covers Finance, shared account services, and the existing client routes. Paths are relative to the configured site. Send money, quantity, rate and price fields as plain decimal strings without exponents. Keep opaque IDs intact. Date-only values refer to a local calendar day. Instants include their UTC offset.

## Authentication and privacy

Use the HttpOnly strict same-site `ledger` session cookie on the web. Android sends `X-Client: android` throughout authentication and the returned token as `Authorization: Bearer <token>` afterward. Every write needs `X-Ledger: 1`. Keep write requests on the configured origin. JSON errors contain an `error` string.

| Status | Client behavior |
| --- | --- |
| 400 | Correct invalid input. Check the stated account, currency, date or precision. |
| 401 | Sign in again or start a fresh passkey ceremony. |
| 403 or 404 | Respect access limits. A private or missing record may be indistinguishable. |
| 409 | Reload the current version and reconcile the intended change. Reusing a request key with different input conflicts. |
| 413 | Reduce the upload or review document storage limits. |
| 423 | Finance is locked. Use the signed-in security routes to unlock it. |
| 428 | Supply the requested password, authenticator code or recovery code. |
| 429 | Back off before trying again. |
| 502 or 503 | A required service is unavailable. Preserve unsent work without retaining credentials. |

For writes requiring `Idempotency-Key`, generate a distinct random value for each intended operation, up to 256 bytes. Keep the same key and payload across transport retries. A retry may return the current resource after later events. Do not queue work for replay under a different sign-in. A journal request can bind itself to the current session's device ID with `X-LifeOS-Device`.

The personal view includes records shared with the caller. The household view includes only explicit household grants. A shared account reveals its actual balance, which can change due to private activity. A linked record must pass every applicable account grant. Narrowing an account grant can make attached entries permanently private. An owner role grants administration of the household. Private holdings, documents, device history and app preferences still belong to their individual members.

Keep session tokens, passwords, codes, passkey ceremony data, receipt contents and invitation or verification links out of URLs sent to servers, logs and analytics. Read single-use tokens from URL fragments, clear the fragment, collect explicit consent and POST the token in the request body. Clear private data on sign-out or revocation. The server enforces current grants when reading history.

## LifeOS Finance

All `/api/v1/finance` endpoints use the same authenticated session, CSRF checks and JSON error format as the legacy API. Identity comes from the session. Amounts and prices are strings. Dates use YYYY-MM-DD. Personal watchlists and owned-only suggestions are suppressed for `scope=household`. No history read calls an upstream provider.

| Method and route under `/api/v1/finance` | Inputs and response |
| --- | --- |
| GET /instruments | Optional q, venue (US, EGX, METALS, FX), kind, scope, cursor. Returns items with venue-qualified id, ticker, name, unit, currency, zone, status, watched, optional ISIN, prices, source, sessionDate, asOf and changePct. Follow nextCursor for the next 100. |
| GET /instruments/{id}/quote | Latest retained raw headline and watch flag, independent of a selected history range. |
| GET /instruments/{id}/coverage | Optional basis. Earliest and latest retained dates, intervals and whether OHLC exists. |
| GET /instruments/{id}/history | Optional from and to are inclusive session dates. Choose day, week or month for interval, raw or adjusted for basis. Optional currency selects the native or household ISO code. Returns instrument, coverage and items in ascending order within the newest 500 buckets. Prepend older pages using nextCursor. Date-only imports use date as the session key. Partial periods are marked. Historical conversion retains nativeClose, fxDate, fxRate, fxSource and fxVersion. It omits candles and reports missingFxDates per page. |
| POST /instruments/{id}/import | Owner only. JSON fields csv, source, basis, preview. Preview first. Returns rows, corrections and unchanged. Confirm with preview false for an atomic batch. Only supply complete permitted data. |
| GET /watchlists | The current member's instruments with the same filters as discovery. |
| PUT /accounts/{id}/archive | Account owner sends version and archived (boolean). Archive requires zero balance, no future entries, no unfinished schedules and no open brokerage position. Linked records remain readable. Restore the account to post or reverse transactions. |
| GET /budgets | Optional month in YYYY-MM and scope mine or household. Returns month and budgetProgress keyed by budget ID. Each result gives monthlyLimit, carried, available, spent, remaining, threshold, missing and status. Missing rates make affected totals partial. |
| GET /schedules/{id}/calendar | Recurring rule owner only. Returns version and dated items with amount, exception and skipped flags. |
| PUT /schedules/{id}/next | Schedule owner sends version, date from the calendar and action. Use skip, amount or reset for one occurrence, future for a new amount from a date onward, and resetFuture to clear it. Both amount and future need a positive decimal amount. A stale version or intended date returns 409. |
| PUT or DELETE /watchlists/{id} | Idempotent membership change. At most 100 watched instruments per member. Does not change ownership or remove history. |
| GET /valuation | Optional as_of date in the installation zone or RFC3339 instant, scope mine or household and mode recorded or corrected. Returns asOf, earliest, mode, netWorth, currency, balances, values, excluded IDs, partial, priceVersions and snapshotRevision when the result matches a saved day. Corrected history takes account of backdated cash entries, reversals and revised quotes observed by the cutoff. An earlier date than the migration baseline returns 400. |
| GET /transactions | Journal entries, posting legs, visibility and reversal links. Optional accountId, kind, from, to, scope, cursor and limit (1–200). The response has transactions and optional nextCursor. |
| POST /transactions | Required Idempotency-Key. Fields kind (income, expense, fee, refund, adjustment or transfer), name, date, accountId, amount. Transfers take toId, toAmount and optional source fee. Adjustments take direction increase or decrease. Expense or income may include splits of 2–20 category, subcategory and amount rows whose exact sum matches the total. Optional tags accepts up to 12 distinct names of 40 characters each. Other fields include currency, note, category, subcategory, shop, rail, documentId, visibility and memberId. For a receipt selected from the signed-in member’s uploads, send documentRevision (positive integer) and documentSha256 (lowercase hex) together with documentId. A changed receipt returns 409. The server checks the original idempotency key before revalidating the receipt on replay. Older clients may send the ID alone. Returns ok and id. |
| POST /transactions/{id}/reverse | Required Idempotency-Key, empty JSON object. Adds negating posting legs and retires linked projections in the same transaction. Returns ok and id. Only the original posting member can reverse. |

Instrument examples include `EGX-COMI`, `US-AAPL`, `METALS-gold21K` and `FX-USD-EGP` (EGP per USD for an EGP household). Plot an observed-price line when a source lacks complete OHLC fields. A legacy PUT or DELETE on a protected journal, funded certificate or equity record returns 409.

### Funded certificates

Use `POST /api/v1/finance/certificates` with a request key and the opening details. Both the funding and payout accounts must be owned, active, non-liability accounts in the same currency. The opening date cannot be in the future or precede either account. Omitting accountId pays into the source. Choose annual or monthly for rate basis and payout frequency independently. Day counts are periodic, actual365, actual360 and 30E360. Supply up to 20 strictly increasing rate changes inside the original term.

```json
{
  "name": "Reserve", "issuer": "Example bank", "amount": "1000",
  "fundingId": "source-account", "accountId": "payout-account",
  "date": "2025-01-31", "endDate": "2027-01-31",
  "rate": "12", "basis": "annual", "frequency": "monthly", "dayCount": "periodic",
  "steps": [{"date": "2026-01-31", "rate": "10"}],
  "reinvest": false, "renew": false, "visibility": "private"
}
```

GET `/certificates/{id}` under the same prefix returns the certificate projection, original terms, version, status and dated flows. The current amount tracks outstanding principal. The initial debit and principal return are adjustments. Reinvested interest increases principal without a cash payment. A closed certificate has zero outstanding principal while the original terms retain the purchase amount. Projected flows can change. Only posted flows affect the ledger.

The member who opened the certificate can POST to `/certificates/{id}/renewal` with version and renew, `/resume` with version after a pause, or `/redeem` with version and optional actual interest and penalty. Use a new request key for each action. Omitted interest uses the accrued estimate. The string `"0"` explicitly waives interest. Penalty cannot exceed gross proceeds. Maturity takes precedence over a late redemption request. Manually tracked legacy certificates keep their original workflow.

### Brokerage positions and performance

POST `/api/v1/finance/positions` with name, market, ticker, accountId, date, quantity, price and optional commission, visibility, memberId and note. Use an active owned EGP account for EGX or USD account for US shares. Quantities and prices allow eight fractional digits. Money uses native currency precision. The purchase price does not become the current quote.

GET `/positions/{id}` returns the position, instrumentId, version, remaining FIFO lots, realized gains, net dividends, active commissions and events. POST `/positions/{id}/events` with the current version, kind, date and any applicable fields. All position writes require a request key. Events use chronological dates through today.

| Kind | Fields and accounting |
| --- | --- |
| buy or sell | Quantity, price and optional commission. Purchases add lots including fees. Sales consume oldest shares first. Commission reduces proceeds. Overselling and overdrafts fail. |
| dividend | Gross amount and optional commission. Net dividends are reported separately from realized gains. |
| split | Positive whole numerator and denominator for new and old shares. Optional cash amount adds a realized distribution. The lot basis is retained. |
| reverse | Today's date and a reason in note. Compensates the latest active event, restoring exact prior lots. Both events remain visible. |

GET `/api/v1/finance/performance?from=YYYY-MM-DD&to=YYYY-MM-DD` accepts scope and accountId. Opening uses the preceding close and closing uses the final day. Responses separate contributions, distributions, priceChange and fxChange for funded certificates and brokerage positions. Missing inputs or a period outside the retained baseline can make results partial. Treat absent values as unknown. Display excluded IDs and preserve the distinction between recorded history and later corrections.

### Market provenance and controls

All routes in this section use `/api/v1/finance`.

- GET `/alerts` lists personal alerts. PUT `/alerts/{listing}` with direction above or below, positive threshold and enabled. DELETE that path to remove the alert. The comparison includes equality and uses the latest retained market observation. A triggered flag describes the current comparison.
- GET `/holdings/{id}/prices` returns the holding owner's override history. POST with a request key, reason, positive price, optional effectiveAt and a future expiresAt. To remove an active override send an empty price and reason text, omitting dates. Effective times must advance. An override applies only to the corresponding holding identity. Never publish a personal price as a market quote.
- GET `/instruments/{id}/identity` returns current securities and earlier revisions. The household owner can POST a full schedule with a request key, name, source, reason, version and 1–50 ordered periods. Supply securityId for updates and version zero for creation. Each period contains ticker, inclusive from and optional exclusive until. Two issuers cannot claim the same ticker on the same exchange at the same time. Preserve the purchase ticker. Use the resolved listing, listingFrom, securityId and identityStatus on the record's stock quote. An unresolved or delisted security has no automatically selected successor price.
- GET `/instruments/{id}/backfills` returns authorization status and a reason when unavailable. Only the owner sees jobs and quota usage. POST a request key, inclusive from and to dates and basis to request up to 3,660 days of daily history. Adjusted data is available for stocks only. POST `/instruments/{id}/backfills/{job}` with a new request key, version and action pause, resume or restart. Restart begins at the first provider page. Previous prices, revisions and import receipts remain. A complete job can have zero rows. Use coverage to determine actual availability.

Backfills need an explicitly authorized server provider. Clients cannot specify an upstream URL, token, source name or cursor. The worker records each attempted request before dispatch. An accepted page, observation revisions and its next checkpoint commit together. Repeated cursors, invalid metadata and malformed pages require review. Retry timing includes provider limits and a rolling server quota.

## Existing client API

Same origin /api, JSON, dates YYYY-MM-DD, timestamps RFC3339, decimal fields always JSON **strings**. IDs are opaque strings. Every POST, PUT or DELETE requires X-Ledger: 1 plus Content-Type application/json (or multipart/form-data for upload). Browser uses HttpOnly cookie, Android sends Authorization: Bearer <token> and X-Client: android on auth calls. Errors {error:string}. Login/setup/join return {ok:true,token?:string} (token Android only), then fetch state. Other mutations return {ok:true} unless stated. Refetch after writes. Never embed credentials.

- GET /api/status -> {authenticated:boolean,fresh:boolean,setupKeyRequired:boolean,smtp:boolean,currencies:string[]}. Signed-out browsers on configured instances only receive authenticated and fresh, both false. Only a fresh instance can set up. Production needs a single-use owner setup key from the operator.
- POST /api/setup {name,email,password,household,currency,setupKey}. POST /api/login {email,password}. POST /api/logout {}. Password minimum 12 chars.
- POST /api/invites {email} owner only returns {ok:true,link:string,sent:boolean}. Invite lasts 7 days. DELETE /api/invites/{id}. Open /#join=TOKEN then POST /api/join {token,name,password} (address bound by invitation). POST /api/link {mode,token} checks a live join or verify-email link without consuming it. Public password reset and redemption are disabled. POST /api/profile {name,household?,currentPassword?,password?}. Owner can rename household. POST /api/members/{id}/reset {currentPassword,code?,password,confirmation} requires an owner session, the owner’s password and any enabled second factor. It directly replaces an active non-owner member’s password and revokes their sessions and pending email change. Password attempts share account limits across networks, with HTTP 429 and Retry-After on exhaustion. DELETE /api/members/{id} disables membership and revokes active sessions and links. Owners see disabled:true and may invite that email again. Only acceptance restores the membership. Rejoining users receive their link by email only. The owner receives link="" and sent=true.
- GET /api/state?scope=mine (default everything visible including privately targeted shares, or scope=household for explicitly household-shared only), 401 if signed out. Response {me:Member,household:string,currency:string,members:Member[],invites:[{id,email,expires}],records:Record[],documents:Document[],rates:{USD:"50.50",EGP:"1"},ratesAt:string,manual:{USD:"51"},netWorth:"1234.50",balances:{recordId:"native amount"},values:{recordId:"base amount"}}. Rates = base currency per 1 unit, include manual overrides. Missing rates mean unvalued, surface to user. Member {id,name,email,role:"owner"|"member"}. POST /api/rates {currency,rate} rate decimal string or "" to restore, owner only. No bank connectivity. State includes egxConfigured (boolean, credential present only) and stockQuotes keyed by visible tracked record ID. Each quote has status (pending, quoted, cached, unavailable), source and optional price (native decimal string), sellPrice (metals only) and asOf (trade, daily snapshot creation or metal feed fetch time, RFC3339). For quoted and cached entries use the returned stock quote price. Otherwise use the saved fallback if present. A missing unit price or missing FX rate leaves values[id] absent. Treat server values and netWorth as authoritative.
- POST /api/records Record create. PUT /api/records/{id} full Record update. DELETE /api/records/{id}. Send version (integer) on edits, 409 on conflict. Create returns {ok:true,id}. Editing/sharing restricted to owner of record. Transact against own accounts only. Optional Idempotency-Key for POST. Omit irrelevant fields. See the OpenAPI Record schema for integer, array and boolean fields.
  - id, version, owner (user ID), kind, name, currency (ISO), amount (positive except account opening), date, visibility ('private' default, 'household', 'member'), memberId (only for member), note
  - kind 'account' supports bank, savings, cash, wallet, asset and liability. Store the opening balance as amount and, if known, the opening date as date. Additional fields include provider, displayOrder (0–999999), note and rail (a payment route such as InstaPay). Debt uses a negative balance and optional positive creditLimit. Archived accounts and owner-only hasHistory are server managed. A past transaction locks the opening balance, currency and debt classification even after reversal.
  - kind 'expense'/'income'/'transfer': accountId, category, date, amount in source account currency, name merchant/source, rail, documentId optional. Transfer also toId and toAmount in destination currency (required for cross-currency). Transactions cannot be more public than their accounts. Base value via values.
  - kind 'gold'/'silver'/'stock': quantity (grams/shares), price (per gram for selected purity/per share), purity (string e.g. 21K or 999), ticker, cost (total), currency, date. Omit market or send "" for manual pricing with a required price. Use market "METALS" only with currency EGP and purity 18K, 21K, 24K for gold or 925, 999 for silver. For METALS, the record price is an optional fallback and stockQuotes[id].price is the dealer buy price per gram, with sellPrice shown for comparison. For "EGX" (verified EGP shares) and "US" (USD) price is the optional fallback. Send ticker as COMI or AAPL. EGX .CA and .EGX suffixes are normalized, as are US share classes such as BRK-B to BRK.B. Do not write quote data into the record. kind 'certificate': amount principal, rate percent, basis annual/monthly, frequency monthly/annual payout, date start, endDate maturity, accountId for payouts, paused optional. Payouts auto-post when due. Optional documentId for each.
  - Recurring rules use subtype expense or income, accountId, category, amount, first date, optional endDate, frequency weekly, monthly or annual, optional timeZone, paused, reminderEnabled and reminderDays (0–31). The server maintains nextDate, exceptions and any future amount change. An exception without an amount skips that day. Reset affected changes before moving the rule.
  - Metals accept weight and weightUnit (g, kg or ozt), metalPriceType (manual, dealer or spot), metalBasis (liquidation or reference), provider, quoteDate, referencePrice, acquisitionFees, workmanship and resaleDeduction. Spot pricing uses spotPrice per pure troy ounce and the selected purity once. Dealer pricing uses the quoted purity directly. State includes metalValues keyed by visible holding ID.
  - Budget fields include name, category, amount (monthly limit), currency (base), rollover (none, surplus or balance), startMonth (YYYY-MM, required with rollover) and threshold (integer percent, default 80). Surplus carries only unused funds. Balance also carries overspending. Current results are returned as budgetMonth and budgetProgress in state. Goals have a target amount, saved progress and endDate. Goals do not duplicate assets.
- POST /api/documents multipart file key file (jpg/png/pdf <= 10 MiB) and optional scan=1 returns {document:Document,receipt?:{merchant,date,amount,text}}. GET /api/documents/{id} download with auth. DELETE /api/documents/{id}. Document {id,name,owner,size:number,created}. Private until linked to a visible record. GET /api/export?from=YYYY-MM-DD&to=YYYY-MM-DD&category=...&scope=mine -> CSV. POST /api/import multipart file (CSV) + accountId + confirm=0/1 -> {rows:[{name,date,category,amount,status}],imported:number}. status valid/duplicate/invalid. Amounts,Date,Description,Shop,Category supported.
- GET /api/release -> {versionCode:number,versionName,url,sha256} or 404. Resolve relative URLs such as /api/app.apk against the configured HTTPS server and refuse cross-origin downloads.

## Review and import

The state response includes historicalValues for visible transactions with a known effective-day conversion to the household currency. An absent key means no conversion is available. Account and asset values continue to use current prices. A refund credits cash and reduces spending. A balance adjustment changes cash without affecting income or spending. The journalKind field identifies these cases in compatibility activity.

The CSV import endpoint accepts inspect=1 to return the headers and file SHA-256. Supply a JSON mapping of amount, date, description and optional shop, category, subcategory, note and rail to their header names. Preview with confirm=0. Resubmit the same account, file and mapping with confirm=1, sha256 and previewHash. Changes to the file, mappings or duplicate status require a fresh preview. Legacy uploads without mapping still work. Export filters also accept accountId, kind and q.

Upload receipts with scan=1. Optional rotate accepts quarter turns in degrees. Supply crop as JSON with x, y, width and height in percentages after rotation. Straighten accepts up to 15 degrees either way. Only the recognition copy is transformed. The response includes document revision, sha256, duplicate warnings and any extracted fields. OCR confidence describes field coverage. The detected text can contain mistakes.

- PUT /api/documents/{id}/review accepts revision, sha256, merchant, date, currency, total, optional items (name, amount), subtotal, discount, tax, tip and confirmMismatch. Save the returned revision before subsequent writes.
- POST /api/documents/{id}/replace accepts file, revision, sha256 and confirmShared=1 when currently shared. Only the owner may retrieve previous file versions using GET /api/documents/{id}?revision=N.
- DELETE /api/documents/{id}?revision=N rejects stale removals. Journal and funded certificate attachments stay protected after reversal or closure. Ordinary linked files must be unlinked first.

## Account, household and security services

Use the shared session for `/api/v1` routes. Profile, preferences and account security remain separate from the Finance unlock grant. POST /api/login and /api/join accept a code when an authenticator is active. Setup and joining accept locale, timeZone and password confirmation. Never store authentication material in offline work queues.

| Route under /api/v1 | Purpose |
| --- | --- |
| GET or PUT /preferences | Member's own display, language, time zone, quiet hours, offline budget, bio, navigation order and favorites. Read before replacing. |
| GET /household | Owner-only access settings, storage, job counts, reported service dates and redacted audit events. A missing backup or restore date gives no evidence of a successful run. |
| PUT /household/members/{id} | Owner sends version, role member or restricted, financeEnabled and quotaMB with currentPassword and code when enrolled. Restricted members may only add or change private records. Disabling Finance pauses schedules. Re-enabling access requires an explicit resume for paused schedules. |
| POST /household/transfer | Owner supplies the active adult recipient's id, exact email in confirmation, currentPassword and code when enrolled. Review the transfer before sending. The recipient needs Finance access. Affected sessions are revoked. |
| GET /security | Current member, devices, lock status, authenticator status, remaining recovery code count and security events. Session IDs here are opaque device references. |
| POST /security/lock or /security/unlock | Lock the current Finance session with an empty object. Unlock with pin or currentPassword. A grant lasts 15 minutes. Five invalid PIN attempts require the account password. |
| POST /security/pin | Set a 6–12 digit pin and matching confirmation, or send both empty to remove it. Supply currentPassword and code when enrolled. |
| POST /security/revoke | Supply another device id or all, currentPassword and code when enrolled. The all option also ends the current session. |
| POST /security/totp/start | Supply currentPassword. Display the returned secret or provisioning uri privately. |
| POST /security/totp/confirm | Within ten minutes, use the initiating session, currentPassword and a current code. Store the returned ten single-use recovery codes securely. Other sessions end. |
| POST /security/totp/disable | Supply currentPassword and a valid authenticator or recovery code. |

### Passkeys

The shared sign-in routes live under `/api/v1/security/passkeys`. A signed-in GET returns enabled, a reason when unavailable, rpId and passkey descriptions. Enrollment and removal require the current password and a code when an authenticator is enabled. A passkey authenticates the account. The Finance lock still applies.

1. POST `/register/start` with name, currentPassword and optional code. The name is a single line of up to 80 characters. Each member can enroll ten credentials per relying party. Pass the returned publicKey creation options through the platform's WebAuthn JSON conversion.
2. POST `/register/finish` in the same session with requestId and credential as a standard WebAuthn JSON object. To remove an enrolled key, POST `/remove` with its id and the same reauthentication fields.
3. For sign-in, POST `/login/start` with an empty object. Use publicKey to request a discoverable credential with user verification. POST `/login/finish` with requestId, credential and optional code. Each ceremony expires after two minutes and can be consumed once.
4. When needsCode is true, there is no session yet. POST the **new** requestId and code to `/login/factor`. This separate approval expires after two minutes or five incorrect attempts. A successful login returns the same session format as password sign-in.

The server accepts only the configured site origin or the explicitly authorized Android signing identity for that site. The public `/.well-known/assetlinks.json` describes the authorized application. On the production host it publishes both `common.get_login_creds` and `common.handle_all_urls` for the same package and signing certificate. Bitwarden checks the latter during native Android sign-in. The app declares the association using `asset_statements` and does not register a web link handler. Protect the release signing certificate pin separately from the downloadable APK's file checksum.

### Profile and email

GET `/api/v1/profile` returns the signed-in member's email, hasAvatar, avatarVersion and any pending email verification. GET `/api/v1/profile/avatar` returns that member's JPEG. POST the same route with currentPassword, optional code and a standard base64 image, or remove=true. JPEG and PNG inputs are limited to 2 MiB, 4,096 pixels per side and 12 megapixels. The server crops a square, caps it at 512 pixels and re-encodes it without the original metadata.

POST `/api/v1/profile/email/start` with the new email, currentPassword and optional code. Resubmission supersedes the previous request. Cancel with `/email/cancel` under the profile prefix using the same reauthentication fields. The recipient explicitly confirms the new address via `/#verify-email=TOKEN` and a public POST to `/api/v1/profile/email/confirm` with that token. A valid token expires after 30 minutes. Confirmation revokes sessions and reset links, queues a notice to the previous address and requires a fresh sign-in.

New invitations accept role and financeEnabled. The invite list includes delivery state. Failed initial deliveries to new members may be retried. Returning members still require direct delivery to the registered address. The outbox encrypts pending mail, checks link validity before sending and discards superseded or expired links. A sent status records SMTP acceptance. A process interruption after acceptance can cause repeat delivery. The verification or invitation token still has one use.
### LifeOS Settings and household access

GET `/api/v1/settings` returns the current account, household name, authenticator status and visible optional locks. Finance can be disabled or locked. Removing an optional PIN uses the app's PIN endpoint with the member's password, second factor when enabled, and empty PIN and confirmation fields. Removing a PIN leaves other locks and private Cinema storage intact. Journal also requires access to Mind.

The owner can open **LifeOS settings → Household** without opening a ledger. GET `/api/v1/settings/household` returns the owner's identity, household name, members, pending invitations and mail availability. GET `/api/v1/household` returns role grants, server revision, available backup timestamps and the recent audit trail. The storage summary and Finance job counts are absent while Finance is locked.

GET `/api/v1/settings/household/members/{id}/apps` accepts an active non-owner member. The owner sees each app's enabled flag, storage allowance in MB, policy version and, for Cinema, maximum age rating. A locked app returns only its identifier and lock state. This endpoint never returns member content, file counts, storage usage, private PINs or session tokens.

Save each app separately through POST `/api/v1/{app}/policy` with member, enabled, quotaMB, version and Cinema's age where applicable. A stale version returns 409. Reload before editing again. The existing role editor handles Finance. Daily, Body and Mind use separate policies and Journal inherits Mind. Changes revoke the matching app's grants and record a household event.

## Owner server diagnostics

`GET /api/v1/settings/server` needs a current household owner session. Available with Finance locked. Settings → Server refreshes on demand. The response includes the running revision, release channel, sample time, uptime, cumulative process CPU time, allocated Go heap objects, open and maximum database pool connections, temporary filesystem space available and total, and bytes received and sent on this process's HTTP listener since startup. The HTTP counters include headers and reset at process restart. They exclude worker network traffic and proxy overhead. The volume is the one used for temporary files and may differ from the database volume.

Each item in `limits` gives the app ID and configured shared file limit in bytes. Daily has separate Body and Mind pools. These figures exclude member allowances and do not measure personal content. Invalid configuration has no limitBytes. Unsupported measurements, future timestamps and missing backup or restore reports are omitted. Dates come from the same operator-supplied LIFEOS_BACKUP_AT and LIFEOS_RESTORE_TEST_AT values as Household. Diagnostics contain no member lists, private counts, filenames, locations, paths, query strings or request data.
### Response times

Owner-only Settings → Server shows a rolling window of up to 1,024 completed JSON handlers since launch. The sample counts 4xx and 5xx responses separately. Median and 95th percentile use nearest rank on successful response times in milliseconds, including JSON encoding. The values exclude network time on the client, middleware denials, static files, successful streams and health probes. They are absent when there are no successful samples. Refresh retrieves a new snapshot. No route, content, user or device fields are recorded for this window.

## Private Finance saves

When the authorized state includes `sync.planWrites`, clients may POST a complete private budget or goal to `/api/v1/finance/plans`. Send the current `X-LifeOS-Device` and a unique `Idempotency-Key`, retained together with the exact payload for retries. Include the record ID and original version together on an edit. The server checks the base currency, current ownership, visibility and revision under the ledger lock. A successful write and its member-scoped receipt commit together. The receipt retains a hash and record ID for late retries, including after deletion.

When `sync.accountWrites` is also true, use the same endpoint with `kind` set to `account` for a full private account save. Send the account currency, decimal opening amount, name, visibility and subtype. Preserve any date, provider, rail, display order, liability credit limit and note. Omitting an optional value clears it. Existing accounts must still be private, active and at the requested revision. The online account rules for retained history and credit limits also apply here.

When `sync.scheduleWrites` is also true, a private `recurring` payment exception includes the schedule ID, version, name, visibility, currency, account ID and version, original next date, chosen occurrence date and action. Send the amount as a decimal string for `amount` and `future`, or an empty string for `skip`, `reset` and `resetFuture`. A stale schedule cannot move an edit forward to the next occurrence.

POST the same headers and body to `/api/v1/finance/plans/status` for a read-only result. A matching receipt returns `posted`. Another payload on that key returns `different`. An `unposted` result can race with an earlier request still in flight. Never issue a fresh key for a retry. Older clients can continue using the records routes.

## Interrupted receipt scans

When `sync.scanWrites` is true, a new multipart `POST /api/documents` with `scan=1` can carry `scanKey` and `scanDevice`. Use a random key of 16–128 bytes and the current session's `sync.deviceId`. Retain both fields with the original file, filename and exact scan settings until the returned owner and SHA-256 are verified. A retry may run OCR again. It returns the existing original instead of consuming the storage quota again. A reused key with different data, wrong session, replaced, reviewed or removed document yields a conflict. Check the document before discarding a failed scan. These fields are not valid on replacement uploads.
