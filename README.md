# wl2yota

Pushes new Wavelog QSOs to a YOTA event station on events.ham-yota.com and, if you
want, keeps that station's entry on the on-air page current.

One static binary, no config files. It talks to your Wavelog and to YOTA, nothing else.

## Why

During December YOTA Month every QSO has to reach events.ham-yota.com, and the
on-air page only helps when it shows who is QRV right now. Exporting ADIF from
Wavelog and uploading it by hand is easy to forget. wl2yota does both for you: it
pushes every new QSO as soon as it is logged and, if you want, publishes the
station's current frequency and mode.

## Requirements

- **Wavelog 3.1 or newer.** The tool uses Wavelog's API v2.
- **A Wavelog API v2 token**, a `wl2_...` key created in Wavelog under your user
  menu → API, with the scope `qso:read`. For `-on-air` add `radio:read`.
- **A YOTA API token**, made on your account page at events.ham-yota.com.
- **Clubstation?** Create the Wavelog token while switched into the clubstation, as
  Club Officer (level 9) or Wavelog admin. A token created by a member below
  officer level only exports that member's own QSOs.

## Install

Download `wl2yota-linux-amd64` or `wl2yota-linux-386` from the
[releases](https://github.com/int2001/wl2yota/releases), make it executable and put
it in your path:

```
install -m 755 wl2yota-linux-amd64 /usr/local/bin/wl2yota
```

Or build it yourself with Go 1.27 or newer: `go build -o wl2yota .`

## Quick start

Set the three connection settings. Environment variables keep the tokens out of the
process list, so prefer them over flags:

```
export WAVELOG_URL=https://log.example.org
export WAVELOG_TOKEN=wl2_...
export YOTA_TOKEN=...
```

Look before you leap. A dry run lists what would be sent and touches nothing:

```
wl2yota -dry-run -qso-since 2026-12-01 | less
```

Happy with the list? Push it once for real, then let the daemon take over:

```
wl2yota -qso-since 2026-12-01
nohup wl2yota -every 15m -on-air > wl2yota.log 2>&1 &
```

The first run without a state file pushes the whole log. `-qso-since` keeps that
first push small; later runs only push what is new anyway.

## Usage

Run it once, by hand or from cron, or keep it running with `-every`. `wl2yota -h`
prints the same from the binary.

| Flag | Environment | Meaning |
|---|---|---|
| `-wavelog-url` | `WAVELOG_URL` | Wavelog base URL, e.g. `https://log.example.org`. Required. |
| `-wavelog-token` | `WAVELOG_TOKEN` | Wavelog API v2 token, `wl2_...`, scope `qso:read`. Required. |
| `-yota-token` | `YOTA_TOKEN` | YOTA API token. Required, except for `-dry-run`. |
| `-yota-station` | `YOTA_STATION` | Your YOTA station: the slug at the end of its API URL. Default `dq0yota`. |
| `-station-id` | `STATION_ID` | Comma-separated Wavelog station location ids. Default: all the token reaches. |
| `-qso-since` | | Only QSOs logged on or after this date, `YYYY-MM-DD`. |
| `-state` | | File that holds the id of the newest pushed QSO. Default: `wl2yota/last_id` in your user config dir. |
| `-every` | | Keep running and push every interval, e.g. `15m`. Minimum `1m`. |
| `-dry-run` | | Print what would be sent to YOTA. Sends nothing, writes no state file. |
| `-on-air` | | Also publish the station as on-air while the newest radio state, or the newest QSO, is younger than 5 minutes. |

Neither the state file nor any output contains a token.

### Once, or from cron

Environment lines go at the top of the crontab, not on the command line:

```
WAVELOG_URL=https://log.example.org
WAVELOG_TOKEN=wl2_...
YOTA_TOKEN=...
*/15 * * * * /usr/local/bin/wl2yota
```

A run with nothing to do prints nothing, so cron stays quiet. It only mails when
something was pushed or went wrong.

### As a daemon

```
wl2yota -every 15m -on-air
```

Both jobs run at once at startup, then the push every `-every` and on-air every
minute. Every tick says what it found, so you can see that it is alive:

```
2026/12/04 15:52:40 pushing every 15m0s
2026/12/04 15:52:40 refreshing on-air every 1m0s
2026/12/04 15:52:40 no new QSOs, Wavelog QSO id 4886
2026/12/04 15:52:40 on-air: clear (radio WLGate updated 7m56s ago, last QSO with DL1ABC 2h5m0s ago)
2026/12/04 15:54:40 no new QSOs, Wavelog QSO id 4886
2026/12/04 15:54:40 on-air: set 14.2055 MHz SSB (last QSO with OE3XY 1m20s ago)
2026/12/04 15:55:40 on-air: still QRV, 14.2055 MHz SSB (last QSO with OE3XY 2m20s ago)
```

Everything goes to stderr, with timestamps. A step that fails is logged and tried
again at its next interval; it never stops the daemon. Stop it with Ctrl-C or a
plain `kill`: the step in flight is cancelled and it exits with 0.

The same command works in tmux. A tmux server only knows variables that were
exported before it started; if yours do not arrive, pass them as flags or restart
the tmux server first.

### Dry run

```
$ wl2yota -dry-run -on-air
QSO_DATE   TIME    STATION    CALL       OPERATOR    BAND MODE     FREQ      GRID
2026-12-01 174236  DQ0YOTA    N9EAT      DL2XYZ      20m  FT8      14.074    EN42
2026-12-02 080000  DK0XYZ     W1AW                   40m  RTTY     7.074     EM12
dry-run: 2 QSOs up to Wavelog QSO id 12 would be pushed; nothing was sent to YOTA
dry-run: on-air: would set 14.074 MHz FT8 (radio IC-7300 updated 30s ago)
```

A dry run reads Wavelog and an existing state file exactly like a real run, so the
list is what the next real run would push. It needs no YOTA token.

## How it works

### The QSO push

- Wavelog exports up to 5000 QSOs per page, ordered by id, starting just above the
  id in the state file.
- Each page goes to YOTA as one ADIF file. Once YOTA accepts it, the id of its
  newest QSO is saved. A page YOTA refuses leaves the state file alone and is
  tried again on the next run.
- YOTA ignores the QSOs it already has, so sending something twice does no harm.
- To push everything again, delete the state file. Linux keeps it at
  `~/.config/wl2yota/last_id`, macOS at `~/Library/Application Support/wl2yota/last_id`.
  The tool creates the file and its directory itself.
- The file holds one number. If it cannot be read, the tool stops with an error
  instead of silently pushing the whole log.
- Run by hand and by daemon under different users, you get two state files, and
  the second one pushes the whole log once.

### The on-air entry

- Wavelog's radio list is read every minute; in a single run, once. The radio with
  the newest state speaks for the station.
- Is that state younger than 5 minutes, YOTA is told the radio's frequency and mode.
- Is it older, or has no mode, the newest QSO is used instead, as long as it ended
  no more than 5 minutes ago. A station that logs normally is QRV without CAT.
  With `-station-id`, only those locations count.
- Is neither fresh, the entry is withdrawn.
- YOTA is only called when something would change. After a start while the station
  is already off the air, the entry is withdrawn once.
- Only the newest radio is published. For satellites the TX frequency is used,
  which is the uplink.

## Exit codes and output

| Code | Meaning |
|---|---|
| `0` | Done, also when there was nothing to do. |
| `1` | Something failed. The message says what was tried, what came back and what to do. |
| `2` | Unknown flag. The usage is printed. |

## Troubleshooting

| You see | Why | Do |
|---|---|---|
| `missing settings: -yota-token (or env YOTA_TOKEN); ...` | A required setting is missing. | Pass the flag or export the variable. |
| `HTTP 401 Unauthorized: {"error":{"code":"invalid_token"...}}` | Wavelog token wrong, revoked or expired, or an old v1 key. | Create a new API v2 token. |
| `HTTP 403 Forbidden: {"error":{"code":"insufficient_scope"...}}` | The token lacks a scope. | Add `qso:read`, or `radio:read` for `-on-air`. |
| `HTTP 404 Not Found` on `/api/v2/qso` | Wavelog is older than 3.1. | Upgrade Wavelog. |
| Only your own QSOs arrive | Clubstation token from below officer level. | Create the token as Club Officer or admin. |
| `the state file ... does not contain a QSO id` | The file is damaged. | Fix it, or delete it to push the whole log. |
| `... the cursor stays at N and the next run tries again` | YOTA refused a page. | The message quotes YOTA's answer. |
| A daemon line ends with `trying again at the next interval` | A step failed and is retried later. | Nothing, unless it keeps happening. |
| Station not shown as on-air | Radio state and newest QSO are both older than 5 minutes, or carry no mode. | Check Wavelog's radio page and the CAT client, or simply log. |

## Not handled

- QSOs edited after their push are not sent again.
- Two runs at the same time are not locked apart; YOTA drops the duplicates.
- `.env` files are not read. Export the variables in your shell: `set -a; source .env; set +a`.

## Build and release

```
go test ./...
go build -o wl2yota .
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o wl2yota-linux-amd64 .
```

Pushing a tag that starts with `v` runs the tests and attaches
`wl2yota-linux-amd64` and `wl2yota-linux-386` to a GitHub Release.

## License

MIT, see [LICENSE](LICENSE).
