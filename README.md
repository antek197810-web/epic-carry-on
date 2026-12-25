<p align="center"><img src="assets/icon-app.svg" width="96" alt=""></p>
<h1 align="center">Epic Carry On</h1>
<p align="center">Carries installed Epic Games Launcher games between computers on a USB stick or disk, without downloading them again.<br><a href="README.pl.md">Polski</a></p>

> **Status: early version.** Copying and installing are tested with a stand-in launcher on emulated Windows. A complete move with the real Epic Games Launcher has not been confirmed yet, so start with a small game.

![Choosing games and drives](docs/send-en.png)

**[Download EpicCarryOn.exe](https://github.com/antek197810-web/epic-carry-on/releases)**

<!-- why -->
## Why it exists

I have two gaming computers, and the Epic Games Launcher makes me download the same game on each of them. With titles of 100–170 GB that means hours of waiting and a busy connection, although the files are already on the computer next to it. Copying the folder is not enough, because the launcher doesn't know the game is installed. Epic Carry On does all of it for you: it packs, checks, unpacks and adds the game to the library.

## How much time it saves

Measured with [CarryOn](https://github.com/antek197810-web/carryon), the Steam version, which has the same copying engine: **Forza Horizon 6 (167 GB) copies in about 8 minutes with a fast SATA SSD connected over USB**, which is about 350 MB/s. Downloading it takes:

- 1 Gb/s: 167,000 MB ÷ 117.5 MB/s ≈ 1,420 s ≈ **24 minutes**, if the line and the server run at full speed all the time,
- 300 Mb/s: **1 h 19 min**,
- 100 Mb/s: **3 h 57 min**.

| Game | Size | 100 Mb/s line | 300 Mb/s line | 1 Gb/s line | **SATA SSD over USB, one copy** |
|---|---:|---:|---:|---:|---:|
| Red Dead Redemption 2 | 150 GB | 3 h 33 min | 1 h 11 min | 21 min | **7 min** |
| Black Myth: Wukong | 130 GB | 3 h 04 min | 1 h 01 min | 18 min | **6 min** |
| Grand Theft Auto V Enhanced | 105 GB | 2 h 29 min | 50 min | 15 min | **5 min** |
| Cyberpunk 2077 | 70 GB | 1 h 39 min | 33 min | 10 min | **3 min** |

Moving a game takes **two copies**, onto the drive and off it, so about 16 minutes for Forza. Verification after copying, if left on, reads the drive once more. Every further computer needs just one copy. You gain the most with a slower line, a data cap or several computers.

<sub>The table is calculated, not measured. Only the Forza time is a measurement; the rest of the USB column assumes the same speed. Internet lines are taken at 94% of their rated speed. Sizes are the storage requirements on the games' Steam pages; the Epic versions may differ. Launchers download compressed data, so a download can be shorter than the size suggests.</sub>

## What USB speed depends on

The slowest link decides: source disk → controller in the drive → port and cable → target disk. The controller (bridge) is the chip in the enclosure or adapter that translates USB to SATA or NVMe.

| Connection | Example controllers | Real speed | 167 GB |
|---|---|---:|---:|
| USB 2.0 (port or cable) | any | 35–40 MB/s | 1 h 10 min – 1 h 20 min |
| Cheap USB 3 stick | basic flash controller | often writes at 20–100 MB/s | 28 min – 2 h 19 min |
| USB 5 Gb/s + SATA SSD | ASM1153E, JMS578 | 350–450 MB/s | 6–8 min |
| USB 10 Gb/s + SATA SSD | ASM235CM, JMS580 | about 500 MB/s, the SATA limit | about 6 min |
| USB 10 Gb/s + NVMe SSD | RTL9210B, ASM2362, JMS583 | about 1000 MB/s | about 3 min |
| USB 20 Gb/s + NVMe SSD | ASM2364 | about 2000 MB/s | about 1.5 min |

- **The port is a limit, too.** A 10 Gb/s controller in a 5 Gb/s port runs at 5 Gb/s.
- **UASP is faster than the old BOT mode**: about 400 instead of 350 MB/s on USB 5 Gb/s. The controller, the port and the system (Windows 8 or newer) all have to support it.
- **Sticks slow down along the way.** They have a small fast buffer, and writing gets much slower once it is full. An SSD is the better choice for games.
- **Heat.** Small NVMe enclosures can overheat and slow down during long copies.
- **When USB beats the internet**, counting both copies: above about 25 MB/s against a 100 Mb/s line, 70 MB/s against 300 Mb/s and 235 MB/s against 1 Gb/s.

<sub>Sources: [Forza Horizon 6](https://unplayed.gg/blog/forza-horizon-6-system-requirements), [other games](https://datacenterdisk.com/steam-machine-ssd/how-much-storage), [USB speed classes](https://www.anandtech.com/show/16942), [USB 2.0](https://linux-sunxi.org/USB/UAS), [UASP and BOT](https://industrialmonitordirect.com/blogs/knowledgebase/usb-30-vs-esata-external-hdd-interface-selection-guide). The figures for cheap sticks are rough.</sub>

<!-- /why -->

## What it does

- Finds the Epic Games Launcher and the games it has installed, wherever they are. Works with the new launcher (the one released as a preview in October 2026) and the old one.
- Splits a game across two or more drives when it doesn't fit on one. Single huge files are split too. Drives can be plugged in together or one after another.
- On the other computer it unpacks the game, closes the launcher, adds the game to its list and starts the launcher again.
- Shows progress, read and write speed (Mb/s and Gb/s, or MB/s and GB/s), free space and the names of files as they go by. Can be paused and resumed.
- After copying, reads the drive back and compares it with the game files byte by byte, before you unplug it. Press the shield icon to check a package again at any time.
- Checks a checksum for every block during install. An interrupted install never leaves a broken game behind.
- One `.exe` (about 9 MB), no installer. Works with FAT32, exFAT and NTFS.

![Copy progress](docs/copy-en.png)

## How to use it

1. **First computer:** start `EpicCarryOn.exe`, select games and drives, press **Copy to drive**.
2. **Second computer:** plug the drive in and start `EpicCarryOn.exe` from the `EpicCarryOn` folder on it.
3. Open **From drive** and press **Install**.

Requirements: 64-bit Windows 10 or 11, with the Epic Games Launcher on both computers.

The program is not code-signed, so Windows SmartScreen may warn you on first start: *More info → Run anyway*.

## If the launcher doesn't show the game

Epic doesn't document how the launcher remembers installed games, and the new launcher is still changing. Epic Carry On writes the same kind of record the launcher writes itself, checks that the launcher kept it, and tells you if it didn't. The files are in place either way, so you can finish by hand: open the **Library**, pick the game, press **Install** and choose the folder that contains the game's folder. The launcher detects the files and verifies them instead of downloading everything.

A copy of the launcher's list from before each change is kept in `%LOCALAPPDATA%\EpicCarryOn\backup`.

## Good to know

- Epic Carry On copies files, not licences. The account on the second computer has to own the game.
- If the game was updated since you copied it, the launcher downloads the difference.
- Some games need extra system components (Visual C++, DirectX, an anti-cheat service) that the launcher normally sets up while installing. If a carried game doesn't start, use **Verify** in the launcher or run the installers from the game's folder.
- Not included: saves kept outside the game folder (Epic's cloud saves usually cover those).
- The original on the first computer is only read, never changed or deleted.
- If the game is already installed on the second computer, files with the same names are replaced and extra ones (such as mods) stay. Replaced files up to 32 MB that differed from the new ones go to an `epic-carry-on-backup` folder next to the game. If replacing fails, the previous version comes back, even after a power cut.
- To be able to add a game, the program ends the launcher, also when it sits in the notification area. It asks first if the launcher is downloading something, and waits if a game is running. You can turn the restart off.
- The only thing the program uses the network for is cover art, which it fetches from Epic's servers by the addresses in the launcher's own catalog.

## Building

All you need is [Go](https://go.dev) 1.25 or newer:

```
go test ./...
go build -trimpath -ldflags "-s -w -H windowsgui -X main.Version=1.0.0" -o EpicCarryOn.exe .
```

Pushing a tag such as `v1.0.0` makes GitHub Actions build the program and publish a release. The package format is described in [internal/pack/format.go](internal/pack/format.go), the launcher's files in [internal/epic/epic.go](internal/epic/epic.go).

To preview the interface on Linux or macOS, point `EPICCARRYON_DATA` at a copy of the launcher's data folder and `EPICCARRYON_DRIVES` at a folder whose subfolders act as USB drives, then `go run .` and open the printed address.

## License

[GPL-3.0-or-later](LICENSE). Licenses of the libraries, the Inter font and the Lucide icons: [THIRD-PARTY-LICENSES.txt](THIRD-PARTY-LICENSES.txt).

An independent, unofficial project, not affiliated with, endorsed or sponsored by Epic Games. Epic Games and the Epic Games Launcher are trademarks of Epic Games, Inc. The games in the screenshots are made up.
