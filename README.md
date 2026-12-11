<p align="center">
  <img src="docs/img/title.png" alt="DBD Region Changer" width="620">
</p>

<p align="center">
  <b>Choose which region Dead by Daylight matches you in.</b><br>
  Free and open source, for Windows and Linux.
</p>

<p align="center">
  <a href="https://github.com/y0f/dbd-region-changer/releases/latest"><img src="https://img.shields.io/github/v/release/y0f/dbd-region-changer?sort=semver&amp;color=2563eb" alt="Latest release"></a>
  <a href="https://github.com/y0f/dbd-region-changer/actions/workflows/ci.yml"><img src="https://github.com/y0f/dbd-region-changer/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-GPLv3-2563eb.svg" alt="License: GPLv3"></a>
</p>

<p align="center">
  <a href="https://github.com/y0f/dbd-region-changer/releases/latest/download/dbdregion-setup-windows-amd64.exe"><b>Download for Windows</b></a>
  &nbsp;|&nbsp;
  <a href="https://github.com/y0f/dbd-region-changer/releases/latest/download/dbdregion-linux-amd64"><b>Download for Linux</b></a>
  &nbsp;|&nbsp;
  <a href="docs/GUIDE.md"><b>Guide</b></a>
</p>

## Use

| 1. Close the game, pick a region | 2. Click **Lock region**, start the game |
|:---:|:---:|
| <img src="docs/img/preview.png" alt="The app with Frankfurt picked from the list of regions" width="340"> | <img src="docs/img/locked.png" alt="The app locked to Frankfurt" width="340"> |

**Unlock** undoes it. A lock stays after you close the app.

## How it works

The game pings a beacon in every region and matches you by the answers. The app's firewall rules
let only one region answer.

```mermaid
flowchart LR
    game([Dead by Daylight]) -- ping --> fw{{Firewall}}
    fw -- passes --> open[Frankfurt]
    fw -. blocked .-x a[Tokyo]
    fw -. blocked .-x b[N. Virginia]
    fw -. blocked .-x c[every other region]

    classDef on fill:#1f6feb,stroke:#1f6feb,color:#fff
    classDef off fill:none,stroke:#8b949e,color:#8b949e
    class open on
    class a,b,c off
```

- **No game files change**, and nothing reads or alters the game's traffic.
- **Windows** rules apply to the game alone. **Linux** rules apply to the whole computer, to the
  beacons only.
- **The game has the last word.** It can still match you elsewhere.

## Regions

Dead by Daylight has servers in the 🟢 regions, but not in the 🔴 ones. London and Ohio come and go.

Sources: [Dead by Queue](https://www.deadbyqueue.com/) (live status),
[PingAim](https://pingaim.com/games/dead-by-daylight/servers/),
[Steam guide](https://steamcommunity.com/sharedfiles/filedetails/?id=3295619803).

Latencies are a sample from Western Europe.

<div align="center">

| Region | Beacon | Latency | Region | Beacon | Latency |
|---|---|--:|---|---|--:|
| 🟢 London | `eu-west-2` | 19 ms | 🔴 Cape Town | `af-south-1` | 161 ms |
| 🟢 Frankfurt | `eu-central-1` | 23 ms | 🟢 N. California | `us-west-1` | 174 ms |
| 🟢 Ireland | `eu-west-1` | 27 ms | 🟢 Oregon | `us-west-2` | 178 ms |
| 🔴 Milan | `eu-south-1` | 35 ms | 🟢 São Paulo | `sa-east-1` | 226 ms |
| 🔴 Paris | `eu-west-3` | 36 ms | 🟢 Hong Kong | `ap-east-1` | 263 ms |
| 🔴 Spain | `eu-south-2` | 40 ms | 🔴 Osaka | `ap-northeast-3` | 264 ms |
| 🔴 Stockholm | `eu-north-1` | 40 ms | 🟢 Tokyo | `ap-northeast-1` | 273 ms |
| 🔴 Tel Aviv | `il-central-1` | 69 ms | 🟢 Seoul | `ap-northeast-2` | 279 ms |
| 🟢 N. Virginia | `us-east-1` | 109 ms | 🔴 Thailand | `ap-southeast-7` | 279 ms |
| 🟢 Ohio | `us-east-2` | 115 ms | 🟢 Singapore | `ap-southeast-1` | 280 ms |
| 🟢 Canada (Central) | `ca-central-1` | 116 ms | 🔴 Malaysia | `ap-southeast-5` | 292 ms |
| 🟢 Mumbai | `ap-south-1` | 145 ms | 🔴 Jakarta | `ap-southeast-3` | 294 ms |
| 🔴 Mexico (Central) | `mx-central-1` | 157 ms | 🟢 Sydney | `ap-southeast-2` | 314 ms |
| 🔴 Hyderabad | `ap-south-2` | 158 ms | 🔴 Bahrain | `me-south-1` | no response |

</div>

A beacon is `gamelift-ping.<code>.api.aws`, UDP port 7770, and echoes what it is sent.

## More

[Guide](docs/GUIDE.md): install, problems, uninstall.
[Building](docs/BUILDING.md): compile and test it.
[Issues](https://github.com/y0f/dbd-region-changer/issues): report a bug.

Licensed under [GPL-3.0](LICENSE). Not affiliated with Behaviour Interactive.
