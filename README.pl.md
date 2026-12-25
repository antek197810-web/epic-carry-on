<p align="center"><img src="assets/icon-app.svg" width="88" alt=""></p>
<h1 align="center">Epic Carry On</h1>
<p align="center">Przenosi zainstalowane gry z Epic Games Launchera między komputerami na dysku USB, bez pobierania ich od nowa.</p>
<p align="center"><b><a href="https://github.com/antek197810-web/epic-carry-on/releases">⬇ Pobierz EpicCarryOn.exe</a></b> · <a href="README.md">English</a></p>

![Wybór gier i nośników](docs/send-pl.png)

> **Wczesna wersja.** Pełne przeniesienie gry z prawdziwym Epic Games Launcherem nie jest jeszcze potwierdzone, więc zacznij od małej gry.

## Dlaczego powstał

Mam dwa komputery do grania i nie chcę pobierać każdej gry dwa razy. Samo skopiowanie folderu nie wystarcza, bo launcher nie wie, że gra jest zainstalowana. Epic Carry On kopiuje pliki, sprawdza je i dodaje grę do biblioteki.

## Ile czasu oszczędza

**Forza Horizon 6 (167 GB, wersja Steam) kopiuje się z dysku SSD SATA na USB w ok. 8 minut.** Pobieranie przez internet 1 Gb/s trwa ok. 24 minut, a przez 100 Mb/s prawie 4 godziny.

| Gra | Rozmiar | 🔌 Dysk USB | 🌐 1 Gb/s | 🌐 300 Mb/s | 🌐 100 Mb/s |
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

Czas USB dotyczy jednego kopiowania. Całe przeniesienie to dwa: na dysk i z dysku.

Prędkość zależy od najwolniejszego elementu: kontrolera w nośniku, portu USB albo dysku w komputerze. Najlepiej sprawdza się SSD na USB 3. Tani pendrive i port USB 2.0 są dużo wolniejsze.

<sub>Zmierzony jest tylko czas Forzy (ok. 350 MB/s), reszta to wyliczenia. Internet liczony przy 94% prędkości łącza. Rozmiary to miejsce wymagane przez wydawców ([1](https://store.epicgames.com/p/genshin-impact), [2](https://store.epicgames.com/p/borderlands-4), [3](https://store.epicgames.com/p/alan-wake-2), [4](https://store.epicgames.com/en-US/p/hogwarts-legacy), [5](https://store.epicgames.com/en-US/p/rocket-league), [6](https://datacenterdisk.com/steam-machine-ssd/how-much-storage)), samo pobieranie bywa mniejsze.</sub>

## Jak używać

1. **Pierwszy komputer:** uruchom `EpicCarryOn.exe`, zaznacz gry i nośnik, kliknij **Kopiuj na nośnik**.
2. **Drugi komputer:** uruchom `EpicCarryOn.exe` z folderu `EpicCarryOn` na nośniku.
3. Wejdź w **Z nośnika** i kliknij **Zainstaluj**.

Potrzebny jest Windows 10 lub 11 (64-bit) i Epic Games Launcher na obu komputerach. Program nie ma podpisu cyfrowego, więc Windows może ostrzec: *Więcej informacji → Uruchom mimo to*.

![Postęp kopiowania](docs/copy-pl.png)

## Warto wiedzieć

- Konto na drugim komputerze musi mieć tę grę. Program kopiuje pliki, nie licencje.
- Gra nie mieści się na jednym nośniku? Podzieli się na kilka.
- Po skopiowaniu program porównuje pliki bajt po bajcie. Oryginału nigdy nie zmienia.
- Zapisy spoza folderu gry nie są przenoszone, zwykle są w chmurze Epic.
- Launcher nie pokazuje gry? W **Bibliotece** kliknij **Zainstaluj** i wskaż folder, w którym leży folder gry. Launcher sprawdzi pliki, zamiast pobierać całość.

<details>
<summary><b>Szczegóły techniczne i budowanie</b></summary>

- Działa z nowym launcherem (Preview, 2026) i ze starym. Epic nie opisuje, jak zapisuje listę gier, więc po jego aktualizacji coś może przestać działać. Kopia listy sprzed każdej zmiany jest w `%LOCALAPPDATA%\EpicCarryOn\backup`.
- Żeby dodać grę, program zamyka launcher, także ten przy zegarze. Najpierw pyta, jeśli trwa pobieranie, i czeka, jeśli działa gra.
- Gdy gra jest już na drugim komputerze, pliki o tych samych nazwach są podmieniane, a mody zostają. Zmienione pliki do 32 MB trafiają do `epic-carry-on-backup` obok gry.
- Gra się nie uruchamia? Użyj w launcherze **Weryfikuj** albo zainstaluj składniki z folderu gry (Visual C++, DirectX, anti-cheat).
- Z internetu program pobiera tylko okładki z serwerów Epic.
- Działa z FAT32, exFAT i NTFS.

Do zbudowania wystarczy [Go](https://go.dev) 1.25 lub nowsze:

```
go test ./...
go build -trimpath -ldflags "-s -w -H windowsgui -X main.Version=1.0.0" -o EpicCarryOn.exe .
```

Format paczki opisuje [internal/pack/format.go](internal/pack/format.go).

</details>

---

Wersja dla Steam: [CarryOn](https://github.com/antek197810-web/carryon) · Licencja: [GPL-3.0-or-later](LICENSE) · [Licencje bibliotek, czcionki Inter i ikon Lucide](THIRD-PARTY-LICENSES.txt)

<sub>Niezależny, nieoficjalny projekt, niezwiązany z Epic Games. Epic Games i Epic Games Launcher to znaki towarowe Epic Games, Inc. Gry na zrzutach ekranu są zmyślone.</sub>
