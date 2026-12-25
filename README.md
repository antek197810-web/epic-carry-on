<p align="center"><img src="assets/icon-app.svg" width="88" alt=""></p>
<h1 align="center">Epic Carry On</h1>
<p align="center">Carries installed Epic Games Launcher games between computers on a USB drive, without downloading them again.</p>
<p align="center"><b><a href="https://github.com/antek197810-web/epic-carry-on/releases">⬇ Download EpicCarryOn.exe</a></b> · <a href="README.pl.md">Polski</a></p>

![Choosing games and drives](docs/send-en.png)

> **Early version.** A complete move with the real Epic Games Launcher has not been confirmed yet, so start with a small game.

## Why it exists

I have two gaming computers and don't want to download every game twice. Copying the folder is not enough, because the launcher doesn't know the game is installed. Epic Carry On copies the files, checks them and adds the game to the library.

## How much time it saves

**Forza Horizon 6 (167 GB, Steam version) copies in about 8 minutes with a SATA SSD on USB.** Downloading it takes about 24 minutes at 1 Gb/s and almost 4 hours at 100 Mb/s.

| Game | Size | 🔌 USB drive | 🌐 1 Gb/s | 🌐 300 Mb/s | 🌐 100 Mb/s |
|:--|--:|--:|--:|--:|--:|
| Red Dead Redemption 2 | 150 GB | **7 min** | 21 min | 1 h 10 | 3 h 35 |
| Black Myth: Wukong | 130 GB | **6 min** | 18 min | 1 h | 3 h 05 |
| Genshin Impact | 110 GB | **5 min** | 16 min | 52 min | 2 h 35 |
| GTA V Enhanced | 105 GB | **5 min** | 15 min | 50 min | 2 h 30 |
| Borderlands 4 | 100 GB | **5 min** | 14 min | 47 min | 2 h 20 |
| Alan Wake 2 | 90 GB | **4 min** | 13 min | 43 min | 2 h 10 |
| Hogwarts Legacy | 85 GB | **4 min** | 12 min | 40 min | 2 h |
| Cyberpunk 2077 | 70 GB | **3 min** | 10 min | 33 min | 1 h 40 |
| Rocket League | 20 GB | **1 min** | 3 min | 9 min | 28 min |

USB times are for one copy. A complete move takes two: onto the drive and off it.

The slowest part sets the speed: the controller in the drive, the USB port or the disk in the computer. An SSD on USB 3 works best. Cheap sticks and USB 2.0 ports are much slower.

<sub>Only the Forza time is measured (about 350 MB/s), the rest is calculated. Internet lines are taken at 94% of their speed. Sizes are the space publishers ask for ([1](https://store.epicgames.com/p/genshin-impact), [2](https://store.epicgames.com/p/borderlands-4), [3](https://store.epicgames.com/p/alan-wake-2), [4](https://store.epicgames.com/en-US/p/hogwarts-legacy), [5](https://store.epicgames.com/en-US/p/rocket-league), [6](https://datacenterdisk.com/steam-machine-ssd/how-much-storage)); the download itself may be smaller.</sub>

## How to use it

1. **First computer:** start `EpicCarryOn.exe`, select games and a drive, press **Copy to drive**.
2. **Second computer:** start `EpicCarryOn.exe` from the `EpicCarryOn` folder on the drive.
3. Open **From drive** and press **Install**.

You need 64-bit Windows 10 or 11 and the Epic Games Launcher on both computers. The program is not code-signed, so Windows may warn you: *More info → Run anyway*.

![Copy progress](docs/copy-en.png)

## Good to know

- The account on the second computer has to own the game. The program copies files, not licences.
- Game too big for one drive? It is split across several.
- After copying, files are compared byte by byte. The original is never changed.
- Saves kept outside the game folder are not included; they are usually in Epic's cloud.
- Launcher doesn't show the game? In the **Library** press **Install** and choose the folder that contains the game's folder. The launcher verifies the files instead of downloading everything.

<details>
<summary><b>Technical details and building</b></summary>

- Works with the new launcher (Preview, 2026) and the old one. Epic doesn't document how it stores the list of games, so a launcher update may break something. A copy of the list from before each change is kept in `%LOCALAPPDATA%\EpicCarryOn\backup`.
- To add a game, the program closes the launcher, also when it sits next to the clock. It asks first if a download is running and waits while a game is running.
- If the game is already on the second computer, files with the same names are replaced and mods stay. Changed files up to 32 MB go to `epic-carry-on-backup` next to the game.
- Game doesn't start? Use **Verify** in the launcher or install the components from the game's folder (Visual C++, DirectX, anti-cheat).
- The only thing the program fetches from the internet is cover art from Epic's servers.
- Works with FAT32, exFAT and NTFS.

All you need to build it is [Go](https://go.dev) 1.25 or newer:

```
go test ./...
go build -trimpath -ldflags "-s -w -H windowsgui -X main.Version=1.0.0" -o EpicCarryOn.exe .
```

The package format is described in [internal/pack/format.go](internal/pack/format.go). To preview the interface on Linux or macOS, point `EPICCARRYON_DATA` at a copy of the launcher's data folder and `EPICCARRYON_DRIVES` at a folder whose subfolders act as USB drives, then `go run .` and open the printed address.

</details>

---

For Steam: [CarryOn](https://github.com/antek197810-web/carryon) · License: [GPL-3.0-or-later](LICENSE) · [Licenses of the libraries, Inter font and Lucide icons](THIRD-PARTY-LICENSES.txt)

<sub>An independent, unofficial project, not affiliated with Epic Games. Epic Games and the Epic Games Launcher are trademarks of Epic Games, Inc. The games in the screenshots are made up.</sub>
