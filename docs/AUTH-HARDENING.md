# Authentication hardening

What is **implemented**, what is **not**, and how to check either claim. Sections 1
and 2 describe shipped behavior and cite the file and the test that prove it.
Section 3 holds the proposals; nothing in it is in the code.

Read this document with the rule in section 4 in mind. An earlier revision mixed a
design proposal into a section headed "implemented", and the mismatch it hid was a
real defect (H1, below).

## Status

| Change | State |
|---|---|
| Argon2id password hashing with random salts | **Implemented in v0.1.13** — `database/accounts/password.go` |
| Legacy SHA-256 verification and login-time migration | **Implemented in v0.1.13** — `database/accounts/accounts.go` (`CheckPassword`) |
| Bounded KDF admission | **Implemented in v0.1.13**, corrected after v0.1.13 — `database/accounts/password.go` |
| Login throttling (per IP and per account) | **Implemented in v0.1.12** — `web/api/public/login_limiter.go` |
| Login lockout fix (H1) | **Implemented after v0.1.13** — commit `b703f82`, unreleased |
| Login limit for requests that arrive together | **Implemented**, unreleased — `internal/attempts` |
| Limit on the codes of sensitive operations | **Implemented**, unreleased — `web/api/AuthSensitive.go` (`VerifySensitive2FACore`) |
| Limits on the auto-discovery key and the share link key | **Implemented**, unreleased — `internal/attempts/secret.go`, `internal/sharelink/sharelink.go` |
| Shared keys from a source of randomness that is meant for secrets | **Implemented**, unreleased — `frontend/src/utils/randomKey.ts` |
| No password login while the setting for it cannot be read | **Implemented**, unreleased — `web/api/public/login.go` (`Login`) |
| Audit lines only for logouts that end a session | **Implemented**, unreleased — `database/accounts/sessions.go` (`EndSession`) |
| 2FA re-enrollment from the panel | **Implemented** — `web/api/admin/2fa.go` (`Rebind2FA`) |
| 2FA code for sign-ins through a provider (OAuth/OIDC) | **Implemented**, unreleased — `web/api/public/oauth_challenge.go` |
| Session list without session tokens | **Implemented**, unreleased — `database/accounts/sessions.go` (`SessionID`) |
| Node answers without agent tokens | **Implemented**, unreleased — `database/models/models.go` (`Client.Token`) |
| Encrypting 2FA secrets or session tokens at rest | **Not implemented** — section 3 |

## 1. Password hashing

### Shipped format

New and changed passwords use Argon2id with a random per-password salt:

| Property | Value |
|---|---|
| Stored shape | `$argon2id$v=19$m=19456,t=2,p=1$<b64-salt>$<b64-hash>` |
| Parameters | `m=19456 KiB`, `t=2`, `p=1` |
| Salt / tag | 16 random bytes / 32 bytes, `base64.RawStdEncoding` |
| Legacy shape | 44-character standard-base64 `sha256(password + "06Wm4Jv1Hkxx")`, no `$` |

The verifier accepts **only the exact shipped parameter set**: it matches the
literal prefix above before decoding. Raising the parameters later therefore
requires teaching the reader the older prefix first, or every migrated account is
locked out.

The low-memory profile is deliberate for small monitoring servers. It is not a
claim about production login latency; no production benchmark was taken.

### Migration

Legacy hashes still verify, and a successful login re-hashes in place with a
compare-and-swap (`WHERE uuid = ? AND passwd = ?`) so it cannot overwrite a
concurrent password reset. The legacy branch stays indefinitely: removing it would
lock out any account that has not logged in since the upgrade.

`ForceResetPassword` (`cmd/chpasswd.go`, the documented recovery path),
`CreateAccountWithDB` (the install wizard) and `UpdateUser` all write the new
format. `ForceResetPassword` and a password change through `UpdateUser` invalidate
sessions.

### Admission

At most two Argon2id evaluations run at once; each holds 19456 KiB. Admission is a
bounded wait, not a refusal:

- a check waits up to 5 seconds for a slot;
- if the wait expires, it returns `ErrPasswordBusy`, the login endpoint answers
  `503` with `Retry-After`, and **no login attempt is consumed**;
- passwords over 4096 bytes are rejected.

The first implementation refused the third concurrent check outright, and the
refusal came back through the same path as a failed password: with two evaluations
already running, every further caller — the administrator with the correct password
included — was told `Invalid credentials`. A saturated pool is now reported as
saturation.

### Rollback

Releases before v0.1.13 cannot verify migrated Argon2id hashes. Keep a pre-upgrade
database backup, or use the older binary's password reset command after rollback.
Do not restore a database backup over newer monitoring data without accounting for
that loss.

### Tests

`database/accounts/password_test.go`:

- random salts: two hashes of one password differ, and both carry the shipped prefix
- legacy hash verifies and reports the legacy format
- wrong password and malformed stored values fail
- oversized passwords are rejected
- a saturated pool reports `ErrPasswordBusy` for both hashing and verification, and
  admits the next check once a slot frees

`web/router/hardening_test.go` (`TestSecurityAndResourceRegressions`) inserts a
legacy hash exactly as an installation would store it, verifies it with
`accounts.CheckPassword`, and asserts the stored value was rewritten with the
Argon2id prefix.

## 2. Login throttling

The policy is in `web/api/public/login_limiter.go`. The buckets are in `internal/attempts`
since 2026-12-30, because other limits use them too. `Login` (`web/api/public/login.go`)
starts an attempt before `CheckPassword`, and the same attempt covers `Verify2Fa`.

### Shipped policy

| Scope | Rule |
|---|---|
| per IP | token bucket: burst 10, refill 1 per 90 s |
| per account | token bucket: burst 5, refill 1 per 300 s |
| response | `429` with `Retry-After` |
| counted | before anything is checked; see "Attempts that arrive together" |
| 2FA | the same buckets; a failed 2FA step consumes from both |
| success | clears the account bucket; the IP bucket is deliberately left alone |

Keys are the source IP and the lowercased username, so an unknown username is
throttled exactly like a real one and the response cannot probe which accounts
exist. It is a bucket, not a lock: it refills, so a legitimate user recovers
without an operator.

Two properties make "a bucket, not a lock" true, and both were wrong in the first
version (H1, fixed in `b703f82`):

1. A denied request must **not create** buckets. The limiter originally looked both
   keys up through the creating accessor, so a request it was about to deny still
   inserted an account bucket. The account map is bounded, so ~4096 requests carrying
   distinct usernames filled it.
2. A full map must **evict**, not fail closed. The full-map branch handed out a
   zero-token bucket that was never stored and so never refilled. Together with
   (1) that produced a hard lockout: every account not already in the map — the
   admin's included — got `429` with a full `Retry-After` for as long as the
   attacker kept the map topped up. Recovery was a process restart.

The map is bounded at 4096 entries per dimension, entries unseen for 30 minutes are
swept every 10 minutes, and a full map evicts the least recently seen entry.

### Attempts that arrive together

Until 2026-12-30 the limit was read before the password was checked and the failure was
recorded afterwards. A password check takes tens of milliseconds, so requests that arrived
together all passed on the same token: of 60 wrong passwords sent at once to a built panel, 60
were checked. The same went for wrong codes with the right password, and for the password of
the re-enrollment below.

`Reserve` now takes a token of both buckets before anything is checked and returns an
`Attempt`, which holds them until its outcome is known:

| Outcome | When | Tokens |
|---|---|---|
| `Fail` | wrong password, wrong or missing code; also any way out of the handler that names no outcome, because it is deferred | lost |
| `Refund` | nothing was judged: the KDF was busy, the database failed, another request finished the same provider sign-in | returned |
| `Succeed` | the sign-in is complete | returned, and the account bucket is full again |

While the last tokens are held by attempts under way, nobody knows yet whether the limit has
been reached. `Reserve` then waits for their outcome, 5 seconds at most, and after that answers
`429` with `Retry-After: 5`. This is what lets right logins in that arrive together, and wrong
ones are refused as soon as the tokens are gone. Refusing at once was tried and dropped
([`REJECTED.md`](./REJECTED.md#credentials)). A success does not forgive attempts that are still
under way, since they may be somebody else's.

What counts attempts, and when:

| Endpoint | Limit | Counted |
|---|---|---|
| `POST /api/login` on the panel, the migration guide and the recovery guide | login buckets, for password and code | before the check, since 2026-12-30 |
| `POST /api/admin/2fa/rebind` | login buckets | before the check, since 2026-12-30 |
| `POST /api/oauth/2fa` | login buckets, and five codes per challenge | before the check |
| `POST /api/admin/2fa/enable` | five codes per enrollment | under one lock with the check |
| every sensitive operation | five codes per account in [a bucket of its own](#the-limit-on-the-codes-of-sensitive-operations) | before the check, since 2026-12-30 |
| `POST /api/clients/register` | ten auto-discovery keys per address, in [a bucket of its own](#the-limits-on-shared-keys) | before the check, since 2026-12-30 |
| the key of the share link, whichever way it comes in | ten keys per address, in a bucket of its own | before the check, since 2026-12-30 |
| `GET /api/oauth` | a bucket of its own per address | in one step; there is nothing to check |

Session tokens, API keys, agent tokens and the one-time tokens of sign-ins and file transfers
have no limit. They are long random strings that the server makes, so there is nothing to
guess. There are no recovery codes.

### 2FA re-enrollment step-up

`POST /api/admin/2fa/rebind` asks the account password so an account that lost its
authenticator can enroll a new one. It checks that password against the **same
buckets** as login, through `ReserveSensitivePasswordCheck` in `login_limiter.go`:
both endpoints ask the same question for the same account, so a stolen session must
not turn re-enrollment into a password oracle the login limiter cannot see.

What this gives up, deliberately: a password is a weaker proof than the factor it
replaces, so an attacker holding **both** a live session and the account password
can attach their own authenticator and keep the account. The alternative is what
this fork had before — an account nobody can recover without shell access — and
that is worse for a single-admin panel. The mitigations in place:

- the password is checked against the login buckets, so guessing here costs the same
  as guessing at the login form;
- the existing factor keeps working until a code from the new one verifies, and the
  stored secret is only overwritten if it is still the one the enrollment started
  against, so a failed or raced attempt changes nothing;
- a completed replacement revokes every other session of that account and writes an
  audit entry at `warn`;
- the enrollment token is bound to one account, expires after 10 minutes, and
  accepts five codes.

The endpoint derives the account from the session, so an account whose session has
also expired still needs the `disable2FA` CLI command on the host.

### The second factor of a provider sign-in

A provider proves who is signing in. That is no second factor, so since v1.6.9 the callback
has refused accounts with 2FA. But only the provider's redirect reaches the callback, and the
browser had nowhere to enter a code. Since 2026-12-30 the panel asks for it:

1. `GET /api/oauth_callback` checks the state and the provider's answer as before. For an
   account with 2FA it creates no session. It starts a challenge, sets the challenge's token
   as a cookie and redirects to `/admin/oauth-2fa`.
2. The page asks `GET /api/oauth/2fa` whether there is a sign-in to finish, for how many
   seconds, and which page comes next. The answer does not name the account.
3. `POST /api/oauth/2fa` with `{"2fa_code": "123456"}` checks the code. Only a right one
   creates the session.

| Property | Rule |
|---|---|
| Token | 32 random characters (about 190 bits), compared in constant time with every pending challenge |
| Lifetime | 5 minutes, in memory only, so a restart ends it as well |
| Use | once. The challenge is removed under a lock before the session is created, so of several right answers at the same time one signs in |
| Wrong codes | the fifth ends the challenge. Each also costs a token of the login buckets, taken before the code is checked, so neither parallel guesses nor a new challenge gives extra tries |
| Per account | 3 challenges; a fourth ends the oldest |
| Withdrawal | no code is accepted once OAuth is off, the provider has been changed or reloaded, or the account has been unbound or has lost its 2FA |
| Refusal | a missing, forged, expired, used or withdrawn token gets the same `401` |
| Audit log | `logged in (OAuth, 2FA)`, and every wrong code at `warn`. A request without a valid token writes nothing, because anyone can send one |

**Why a cookie.** In the address of the page the token would end up in the browser history, in
access logs and in `Referer` headers. The sign-in already keeps its `oauth_state` in a cookie,
and this one is `HttpOnly`, `SameSite=Lax`, `Secure` when the panel is reached over HTTPS, and
limited to the path `/api/oauth/2fa`. The page has no use for the token, so no script can read
it. The path keeps it off every other request, and `Lax` keeps it off a POST that another site
triggers.

**Why the page is below `/admin`.** An installed theme answers the public addresses and does not
have this page. Everything below `/admin` is the panel's own, and the migration and recovery
guides serve it too. Each of them opens its own page after the sign-in (`RegisterOAuth`).

As at the login form, the same code can be used again until its time window is over. Pinned by
`web/api/public/oauth_secondfactor_test.go`, by `web/router/oauth_secondfactor_test.go` on a
private panel, and in a browser by `frontend/script/oauth-2fa.spec.py`.

### Where the second factor is actually checked

`rpc.MarkSensitive` (`pkg/rpc/sensitive.go`) is the registry, and
`web/rpc/jsonrpc/transport.go` is the **single** place it is consulted: every HTTP
entry point (API, WebSocket, and the gin handlers bridged with `CallFromGin`, the MCP
endpoint among them) goes through `dispatchWithSensitive` before the handler runs.
`jsonrpc.Dispatch` lies behind that check, so a handler outside the package must not call
it with a request. The reviewed list is pinned
by `TestSensitiveMethodsAreAnExplicitList`, and
`TestEverySensitiveMethodRefusesASessionWithoutASecondFactor` walks that whole list
to prove each one refuses a session that has 2FA and no code. Accounts without 2FA
pass the gate — `VerifySensitive2FACore` returns nil for them — which is why the
panel only prompts when the account has a factor enrolled.

**One path does not pass through it.** A plugin declaring `allowSystemRPC` calls
`server.call`, which reaches `rpc.CallWithContext` → `pkg/rpc/invoke.go` and invokes
the handler directly. So a plugin could call `admin:dbExec` or `admin:exec` without
a code, and until 2026-12-09 nothing gated the grant either: `admin:setPluginEnabled`
was not sensitive, `POST /api/admin/plugin/enabled` carried no `RequireSensitive2FA`,
and the plugin page never asked. A session cookie alone could therefore install a
plugin and let it run the statements `admin.dbquery.go` says a stolen session must
not reach.

`admin:setPluginEnabled` is now in the reviewed sensitive list, and the plugin page
asks for the code before the switch moves (the approval dialog reuses the same
field, prefilled, because a TOTP window can expire while someone reads the
permission list). Disabling goes through the same gate because the mark is per
method — one gate, checked in one place. What this closes is the *grant*; it does
not put a code in front of every plugin RPC, which would make plugins unusable.
`frontend/script/sensitive-callers.test.mjs` fails if a page names a sensitive
method without setting `2fa_code`.

The same reasoning reached the backup restore, which was not on that list because it
is not an RPC method. `POST /api/admin/upload/init` with `purpose=backup` stages an
archive that replaces users, sessions, API keys and settings and then restarts into
it — strictly more than `dbExec`, which needs a code — and it needed none. With the
backup download open to the same session, the whole takeover was: download, edit,
stage, restart. The gate is now on the purpose (`upload.Handler.SensitivePurposes`,
checked in `Init` so nothing is staged before the refusal), the panel asks for the
code before opening the file picker, and `frontend/src/lib/chunkUpload.ts` carries
`X-2FA-Code` on the requests that create and publish an upload. Theme uploads stay
open, and so do packages for a plugin that is new or disabled: those are inert until
the plugin is enabled, and enabling is gated.

**Creating an account and changing a role joined the list on 2026-12-29**
(`admin:createUser`, `admin:setUserRole`). An account outlives the session that made it, and
a raised role makes an administrator of one that exists. Creating an API key, changing a
password and restoring a backup leave access behind too and already asked for a code. A
demotion asks as well, because the mark is per method. The accounts page asks for the code
when the signed-in account has 2FA. Pinned by `TestMakingAnAdministratorNeedsASecondFactor`.

**The MCP endpoint had no such gate for any method (closed 2026-12-29).** `/mcp` answers only
with `NEKOMARI_MCP=1` and only to a session, but it called `jsonrpc.Dispatch` directly, so
`admin:exec`, `admin:dbExec` and the export of secrets needed nothing more than that session.
It goes through `CallFromGin` now, and a client sends the code as `2fa_code` in the method's
`params`. The same change gives the audit log the account and address of these calls, which
were empty. Pinned by `TestSensitiveMethodsNeedASecondFactorHereToo`, which takes every
marked method through the endpoint.

**Replacing an enabled plugin was the exception that reasoning missed (closed
2026-12-29).** The installer restarts an enabled plugin after a reinstall, and the
approval hash covers the declared permissions, not the code. A package with the same
`short` and permissions therefore ran at once under the old grant, from a session
cookie alone. `plugin.InstallZipAuthorized` now asks before it unloads or removes
anything, using the `short` in the package's own manifest, and both the upload merge
and the market install answer it with `VerifySensitive2FA`. The refusal is a `403`
with `data.second_factor` set to `required` or `invalid`; a refused upload keeps its
chunks, so the page asks for the code and repeats only the merge. Plain
`plugin.InstallZip` refuses outright, so a new caller fails closed. Every plugin
install also writes an audit line with its version and origin. Pinned by
`TestReplacingAnEnabledPluginNeedsASecondFactorAndIsAudited`. As with every gate
here, an account without 2FA is let through.

Pinned by `TestSensitivePurposeRequiresASecondFactorAtInit`, whose control case is
a theme purpose that must still return 200.

**The backup download asks as well since 2026-12-29.** The archive holds every credential the
panel stores, so `GET /api/admin/download/backup` carries `RequireSensitive2FA`, which refuses
before anything is archived. The browser downloads the file itself, because an archive can be
too large to hold in the page, so the panel sends the code in the query (`2fa_code`); other
callers can use the `X-2FA-Code` header. Pinned by `TestBackupDownloadNeedsASecondFactor`.

Measured end to end on a scratch instance with a real TOTP (secret written into
`users.two_factor`, then a normal login carrying the code):

| Request | Answer |
|---|---|
| `POST /api/admin/upload/init` `purpose=backup`, no header | **403** `2FA code is required` |
| same, `X-2FA-Code: <code>` | **200** with an `upload_id` |
| `purpose=theme`, no header | **200** — the gate is on the purpose, not the handler |
| `admin:setPluginEnabled` over RPC2, no code | **-32041** `2FA code is required` |
| same, `2fa_code` in params | reaches the handler (`-32603` no such plugin; `-32044` since 2026-12-29) |

The last row is the one that matters for reading a refusal: `-32041` is the gate, and so is
`-32029` since 2026-12-30, when there are no tries left. Any other code is a permitted call
arriving at a handler that then fails.

**Enabling a plugin approves its pages too (since 2026-12-29).** A plugin's page,
a public one included, and HTML in the text of its settings form run script with the session
of whoever opens them. For an admin that is as much as `allowSystemRPC`, and a plugin that
declared no permission had it for free. `plugin.SetEnabled` now asks for both at once, with
the same `requires_approval` answer.

- Only a plugin installed from then on is asked about. `state.json` records
  `pages: unapproved` when its files arrive and `approved` after the question. A plugin
  without that entry was there before and keeps what it had, also when it is updated while
  it is on. Deleting it, or installing a package over it while it is off, makes it a new one.
- `plugin.PagesMayRun` is the one place that decides whether such HTML may run. For a new
  plugin the answer is also no while it is off, because a package for a plugin that is off
  needs no second factor. The file routes then add `Content-Security-Policy: sandbox`, so a
  page opened by its address has neither script nor access to the panel, and the settings
  form reduces the text to formatting and links (`run_html` in
  `admin:getPluginConfiguration` and `admin:listPluginNotificationChoices`).
- Two limits. A damaged `state.json` loses the entry with all other approvals, and the plugin
  then counts as one from before. The settings text of a theme is not covered; that is D10 in
  [`OPEN-WORK.md`](./OPEN-WORK.md).

Pinned by `internal/plugin/pages_test.go`, with one test for new plugins and one for plugins
from before the upgrade.

### The limit on the codes of sensitive operations

Until 2026-12-30 a signed-in session could send any number of codes. `VerifySensitive2FACore`
is where all of them end up: the methods of the registry, the `RequireSensitive2FA` routes, the
password change, a new terminal, the start of a restore and the replacement of an enabled
plugin. It now takes a try before it checks a code, as the login form does.

| Property | Rule |
|---|---|
| Key | the account of the session, whichever operation or transport. A code is always checked for that account, so a limit per address or session would only give more tries |
| Tries | token bucket: burst 5, refill 1 per 300 s |
| Login form | shares nothing with it. Anyone can send wrong logins, and they must not stop the owner's work; codes mistyped at work must not keep the owner from signing in |
| No code | costs nothing, and is answered `required` also while there are no tries left. It is how a page finds out that it has to ask |
| Right code | gets its try back, so any number may arrive together. It does not forgive wrong ones: somebody may be guessing with a stolen session, and would get new tries whenever the owner works |
| Database fault | gets its try back |
| No tries left | `429` with `Retry-After` over REST, `-32029` over JSON-RPC. The data is `{"second_factor": "throttled", "retry_after": <seconds>}`, the message names the seconds as well, and MCP passes the message on. Nothing has been changed, and a staged upload stays |
| Audit log | a `warn` line for every wrong code, with the account, the address and the operation; the one that takes the last try says `too many invalid 2FA codes`. The `429`s after it are not logged, because there can be any number |

What this gives up:

- Whoever has a stolen session can use up the tries of its owner. Ending that session asks for
  no code, and a try is back within five minutes after that.
- The tries are kept in memory, as those of the login form are, so a restart gives them back.
  Restoring a backup restarts the panel and asks for a code. A change of the metric store that
  needs a structure upgrade also restarts it, into the upgrade guide.
- A page cannot see why a terminal's WebSocket was refused. The text there says to wait after
  too many attempts, but not for how long.

Forgiving on a right code and one budget with the login form are in
[`REJECTED.md`](./REJECTED.md#credentials).

### The limits on shared keys

Two keys belong to no account. With the auto-discovery key an agent registers its node, and with
the key of the temporary share link a visitor uses a private site until the link expires. Until
2026-12-30 both could be tried without limit: of 60 wrong ones sent at once to a built panel, 60
were checked. Now it is ten. `attempts.SharedSecret` has the rule, and each key has a limit of its
own:

| Property | Rule |
|---|---|
| Counted by | the address of the caller, as nothing else is known. In IPv6 it is the network of 64 bits, because one computer can use every address in it |
| Tries | token bucket: burst 10, refill 1 per 60 s, taken before the key is compared |
| Right key | gets its try back, so a fleet can register at once, and everybody in an office can open the link. It does not forgive wrong ones |
| The same wrong key again | costs a try once in 30 minutes. It may come ten times in a row and then every 10 s; what is beyond that has to wait too |
| No key | costs nothing |
| Settings that cannot be read | `500`, or `-32603` over JSON-RPC. Nobody gets in, and the try is given back |
| No tries left | nothing is compared, so the right key has to wait like any other. `429` with `Retry-After` over REST and for a WebSocket that is being opened, `-32029` with `{"retry_after": <seconds>}` over JSON-RPC |
| Other limits | share nothing with it. Whoever has used up the tries at one key can still use the other one, sign in and send 2FA codes |
| Audit log | a `warn` line for every wrong auto-discovery key that costs a try, and one for the last try at a share link. The `429`s are not logged. All addresses together get ten lines at once and then one every three minutes, because anybody can cause them |

**Why the same wrong key costs one try.** An agent that was installed with an old key sends it
after every restart. A browser keeps the key of a link that has ended, and sends it with every
request. Neither is guessing, and if each request counted, one of them would keep everybody at
its address out.

**Where the share link key is checked.** Only in `internal/sharelink`, which every way in uses:
the link itself (`/?temp_key=`), the cookie on REST routes, the JSON-RPC dispatcher behind POST,
WebSocket, the REST bridge and MCP, and `/api/clients`. There used to be three copies of this
check, and two of them compared the key with `!=`, which does not take constant time.

- The link itself is always checked. With a wrong key the page still opens, but without the
  cookie, and its requests are refused. When there are no tries left, a private site answers the
  link with `429` instead.
- The cookie is looked at only where the answer depends on it: not on a public site, and not for a
  caller who has signed in.
- The public settings are always answered, because the login page needs them. Only the right key
  makes them say that the site is not private.
- A connection whose key was right asks again with every message, without a try
  (`sharelink.Recheck`). It ends with the link, but not because of wrong keys that others at its
  address send.

**A setting that could not be read.** `config.GetAs` took every error for a setting that does not
exist, and saved the default. One failed read could thus make a private site public for good, or
delete the auto-discovery key. Now the default is saved only for a setting that does not exist,
and the JSON-RPC dispatcher refuses visitors while it cannot tell whether the site is private.

What this gives up:

- While an address has no tries left, the right key has to wait there as well. A try is back within
  a minute, but somebody who goes on guessing there may take it first. Behind a proxy that the
  panel does not trust (`trustedProxyCIDRs` in `internal/server/runtime.go`), everybody has the
  address of the proxy and shares its tries, as at the login form.
- An agent exits when its registration is refused, also when it only has to wait. Its service
  starts it again. But the systemd unit of `agent/install.sh` sets no `RestartSec`, and systemd
  gives up after five quick starts, so there somebody has to start it again.
- Somebody with many addresses has the tries of each: ten, and then 1,440 a day. Against that only
  the length of the key helps. The panel's pages make 24 characters for auto-discovery and 8 for a
  share link; an auto-discovery key that is typed in has at least 12. Length helps only if nobody
  can work the key out, so the pages take it from `crypto.getRandomValues`
  (`frontend/src/utils/randomKey.ts`). Until 2026-12-30 it came from `Math.random`.
- The tries are kept in memory, as those of the login form are, so a restart gives them back.

Five other ways to do it are in [`REJECTED.md`](./REJECTED.md#credentials).

### What the session list shows

`admin:getSessions` lists the sessions of every account. Each is named by
`accounts.SessionID`, a shortened SHA-256 of its token, and `admin:deleteSession` accepts
nothing else (since 2026-12-29). The token stays out of every answer: `models.Session` does
not serialize it. Pinned by `TestSessionListNamesSessionsWithoutTheirTokens` and
`TestSessionsAreRevokedByTheirListedIdentifier`. `TestReadMethodsAnswerWithoutLoginSecrets`
calls every `get` and `list` method as an admin and looks for session tokens, password hashes,
2FA secrets, API keys and agent tokens in what comes back.

### What a logout leaves behind

`GET /api/logout` needs no login, so anybody can send it any token as often as they like.
`accounts.EndSession` looks the token up, deletes the session and returns the account whose session
it was. Only then does `Logout` write `logged out` to the audit log, with that account. Until
2026-12-30 every request left such a line, without an account, and the lines stay for 30 days.

- A token that signs nobody in ends nothing: no cookie, or one that is made up, expired or already
  ended, or whose account is gone. The caller is sent to the home page as after any logout.
- The lookup comes before the delete. It remembers unknown tokens for ten seconds, where a delete
  takes the write lock of the database for each of them.
- Of several logouts of one session that arrive together, only the one that deleted it is logged.
- If the database fails, the session may still work for somebody who has its token. The answer is
  `500` and says so, and nothing is logged as a logout. The browser forgets its cookie in any case.

### Where an agent token can be read

Whoever holds a node's agent token can report as that node. `admin:getClientToken` is the way to
read one. Operators and administrators may call it (over REST, administrators only), an account with
2FA has to send a code, an API key needs the exact `agents:token:read` grant, and every read leaves
an audit line. Until 2026-12-30 an administrator's `admin:listClients`, `admin:getClient` and
`common:getNodes` answered with the same tokens and none of these checks.

`models.Client` does not serialize the token now, so no answer that describes a node contains it,
whoever asks and over whichever transport. What has to carry a token names it:

- `admin:getClientToken`, and `admin:rotateClientToken` for the replacement it has just made;
- the configuration export with secrets, which asks for a code, and the import of such an export;
- `admin:addClient` and an agent's own registration with the auto-discovery key. Each returns the
  token of the node it has just created and of no other, without a code. `admin:addClient` leaves
  it out for an API key.

The panel reads the token when the install dialog opens and when "Show token" is pressed in the edit
dialog. It asks for a code when the server refuses for want of one: an RPC refusal carries
`data.second_factor` (`required` or `invalid`) like the REST ones, so the page does not match text.
The token is gone when the dialog closes, and the next opening asks again.

Pinned by `TestAnswersAboutNodesCarryNoAgentToken`, `TestReadingAnAgentTokenAsksForASecondFactor`,
`TestDraftConfigImportKeepsAnExportedCredential` and `frontend/script/node-token.browser.spec.py`.

### Interaction

- `DisablePasswordLogin` short-circuits before the limiter; skip throttling there. While the setting
  cannot be read, the login form answers `500` at the same point: no password is checked, no session
  is created and no try is used up. Until 2026-12-30 such a login went on as if passwords were
  allowed. A stored value that is neither `true` nor `false` cannot be read either;
  `nekomari permit-login` replaces it.
- A provider sign-in without 2FA is refused while the buckets are empty and never charges them.
  With 2FA its codes are charged as described above.
- A saturated KDF (`503`) does not consume an attempt.
- Neither does a login that ends with `500` because the account or its factor could not be read.
  It creates no session either. Until 2026-12-30 an account that could not be read after its
  password was right passed for one without 2FA.

### Tests

`internal/attempts/attempts_test.go` pins the buckets: tries that come back one by one, the
bounded maps, the TTL sweep and the H1 lockout itself (a full account map must not deny an
account absent from it). On a fake clock it also pins what overlapping attempts get: how many
are under way at once, who is let in or refused when one ends, and when waiting ends.
`web/api/public/login_limiter_test.go` pins the login policy on top of them: the account
burst, the IP bucket across many usernames, the account bucket across many IPs, the reset on
success, and that the re-enrollment step-up shares the login buckets.

`web/api/public/login_burst_test.go` sends 60 logins at the same moment, six ways, and counts
the answers as well as the passwords that were really checked: five for an account, ten for an
address. Right logins that arrive together must all get in and leave the limit untouched, and a
database fault must not skip the second factor. `web/router/login_burst_test.go` spreads one
burst over the panel and both guides. The bursts for the other endpoints in the table above are
in `web/api/admin/2fa_test.go`, `oauth_secondfactor_test.go` and `oauth_test.go`.

`web/api/public/login_test.go` (`TestLoginIsRefusedWhileTheSettingForItCannotBeRead`) sends more
right passwords than the limit allows while the setting cannot be read, and then checks that there
is no session and no audit line, that the limit is untouched and that the setting is what it was.

`web/api/public/logout_test.go` pins what a logout leaves behind: 50 requests for each kind of token
that ends nothing, the number of writes, ten logouts of one session at once, and a database that
fails at the lookup or at the delete. `web/router/sessions_test.go`
(`TestOnlyALogoutThatEndsASessionIsAudited`) repeats the main cases through the real router.

`web/api/sensitive_2fa_limit_test.go` pins the limit on the codes of sensitive operations: 60
wrong codes at once of which five are checked, right codes at once that all pass and cost
nothing, requests without a code, a database fault, one account next to another, the refill on
a fake clock, and what the caller and the audit log are told.
`web/router/sensitive_2fa_limit_test.go` spreads 60 wrong codes over 14 ways in (REST, JSON-RPC
as a single call, a batch and over WebSocket, MCP, a terminal) and counts the same five. It also
checks that neither this limit nor that of the login form uses up the other.

`internal/attempts/secret_test.go` pins the rule for shared keys on a fake clock: 60 wrong ones at
once of which ten are compared, 60 right ones among nine wrong ones that all pass, one old key
for six hours, the refill, a fault, IPv6 networks and the cap on log lines.
`internal/sharelink/sharelink_test.go`, `web/api/client/autoDiscovery_test.go` and
`web/public/share_link_test.go` repeat the bursts with the panel's settings, for the share link,
the registration and the page. `web/api/share_key_test.go` and
`web/rpc/jsonrpc/private_site_test.go` pin when the share link key is looked at, how each outcome
is answered, and that a private site stays private through a failed read.
`web/router/shared_secret_limit_test.go` spreads 60 wrong share link keys over seven ways in (three
REST routes, JSON-RPC, both WebSockets, MCP) and counts the same ten. It also uses up each limit
in turn, those of the login form and of sensitive operations included, and checks that the others
still let the right one in. `internal/config/config_test.go` covers the failed read itself.
`frontend/script/random-key.test.mjs` pins how the pages make a key: every character equally likely,
and an error instead of a key where the browser has no Web Crypto.
`frontend/script/generated-keys.browser.spec.py` presses both buttons in a browser.

`web/api/admin/2fa_test.go` (`TestRebindReplacesFactorOnlyAfterPasswordAndCode`)
covers the replacement itself: a wrong password changes nothing, a correct one
issues a replacement enrollment, the stored factor keeps working until the new code
verifies, and completing it replaces the secret and revokes the other sessions while
keeping the caller's. Route registration and the route's exemption from
`RequireSensitive2FA` are pinned by `web/router/hardening_test.go`
(`RebindRouteIsRegisteredAndNeedsNoFactorCode`).

## 3. Not implemented

These are proposals. None of them is in the code, and a later session should not
treat this section as a description of behavior.

- **2FA secrets at rest.** `users.two_factor` is stored as the base32 secret.
  Encrypting it needs a key-management story for a single-binary deployment.
- **Session tokens at rest.** `sessions.session` is stored in plaintext, so a backup and a
  database query contain working tokens. Both ask accounts with 2FA for a code.
- **A `migrate-hash` report.** An optional command reporting how many accounts
  still hold a legacy hash, so "we think we migrated" is measurable.
- **Higher Argon2id parameters.** `m=64 MiB, t=3, p=4` was the original suggestion.
  It was not adopted: the panel is expected to run on small monitoring servers, and
  the stored prefix pins the parameter set, so raising it needs an older-parameter
  reader first.

## 4. How to verify a claim here

Every "implemented" row above names a file, and every behavior it describes has a
test. When changing auth code, keep that property:

- a design that is not in the code belongs in section 3, marked as a proposal;
- an "implemented" claim that no test exercises is a claim, not a fact.

The reason is H1. The previous revision of this file described the throttling policy
in proposal form under an "implemented" heading, and the code did not match it: the
proposal said "a bucket, not a lock", and the implementation could lock the only
admin out permanently. The document's own claim is what stopped anyone from
re-deriving the behavior from the code. The defect was found by reading the
implementation, not the plan.
