<p align="center"><img src="assets/icon-app.svg" width="96" alt=""></p>
<h1 align="center">Epic Carry On</h1>
<p align="center">Przenosi zainstalowane gry z Epic Games Launchera między komputerami na pendrivie lub dysku USB, bez pobierania ich od nowa.<br><a href="README.md">English</a></p>

> **Status: wczesna wersja.** Kopiowanie i instalacja są przetestowane z zastępczym launcherem w emulowanym Windowsie. Z prawdziwym Epic Games Launcherem pełne przeniesienie gry nie jest jeszcze potwierdzone, więc zacznij od małej gry.

![Wybór gier i nośników](docs/send-pl.png)

**[Pobierz EpicCarryOn.exe](https://github.com/antek197810-web/epic-carry-on/releases)**

<!-- why -->
## Dlaczego powstał

Mam dwa komputery do grania, a Epic Games Launcher każe pobierać tę samą grę na każdy z nich osobno. Przy tytułach po 100–170 GB to godziny czekania i zajęte łącze, choć pliki leżą już na komputerze obok. Samo skopiowanie folderu nie wystarcza, bo launcher nie wie, że gra jest zainstalowana. Epic Carry On robi całość za Ciebie: pakuje, sprawdza, rozpakowuje i dopisuje grę do biblioteki.

## Ile czasu to oszczędza

Zmierzone w [CarryOn](https://github.com/antek197810-web/carryon), wersji dla Steam z tym samym silnikiem kopiowania: **Forza Horizon 6 (167 GB) z szybkiego dysku SSD SATA podłączonego przez USB kopiuje się ok. 8 minut**, czyli z prędkością ok. 350 MB/s. Pobranie jej z internetu trwa:

- 1 Gb/s: 167 000 MB ÷ 117,5 MB/s ≈ 1420 s ≈ **24 minuty**, gdy łącze i serwer cały czas dają maksimum,
- 300 Mb/s: **1 h 19 min**,
- 100 Mb/s: **3 h 57 min**.

| Gra | Rozmiar | Internet 100 Mb/s | Internet 300 Mb/s | Internet 1 Gb/s | **SSD SATA na USB, jedno kopiowanie** |
|---|---:|---:|---:|---:|---:|
| Red Dead Redemption 2 | 150 GB | 3 h 33 min | 1 h 11 min | 21 min | **7 min** |
| Black Myth: Wukong | 130 GB | 3 h 04 min | 1 h 01 min | 18 min | **6 min** |
| Grand Theft Auto V Enhanced | 105 GB | 2 h 29 min | 50 min | 15 min | **5 min** |
| Cyberpunk 2077 | 70 GB | 1 h 39 min | 33 min | 10 min | **3 min** |

Pełne przeniesienie to **dwa kopiowania**: na nośnik i z nośnika, więc dla Forzy ok. 16 minut. Włączone sprawdzanie po kopiowaniu odczytuje nośnik jeszcze raz. Kolejny komputer to już tylko jedno kopiowanie. Najwięcej zyskujesz przy wolniejszym łączu, limicie danych i kilku komputerach.

<sub>Tabela to wyliczenia, nie pomiary. Zmierzony jest tylko czas dla Forzy, reszta kolumny USB zakłada tę samą prędkość. Łącze: 94% prędkości nominalnej. Rozmiary to wymagane miejsce z kart gier na Steam, wersje z Epic mogą się różnić. Launcher pobiera dane skompresowane, więc pobieranie bywa krótsze, niż wynika z rozmiaru.</sub>

## Od czego zależy prędkość USB

Liczy się najwolniejsze ogniwo: dysk źródłowy → kontroler w nośniku → port i kabel → dysk docelowy. Kontroler (mostek) to układ w obudowie lub przejściówce, który tłumaczy USB na SATA albo NVMe.

| Połączenie | Przykładowe kontrolery | Realna prędkość | 167 GB |
|---|---|---:|---:|
| USB 2.0 (port lub kabel) | dowolny | 35–40 MB/s | 1 h 10 min – 1 h 20 min |
| Tani pendrive USB 3 | prosty kontroler pamięci flash | zapis często 20–100 MB/s | 28 min – 2 h 19 min |
| USB 5 Gb/s + SSD SATA | ASM1153E, JMS578 | 350–450 MB/s | 6–8 min |
| USB 10 Gb/s + SSD SATA | ASM235CM, JMS580 | ok. 500 MB/s, limit SATA | ok. 6 min |
| USB 10 Gb/s + SSD NVMe | RTL9210B, ASM2362, JMS583 | ok. 1000 MB/s | ok. 3 min |
| USB 20 Gb/s + SSD NVMe | ASM2364 | ok. 2000 MB/s | ok. 1,5 min |

- **Port też ogranicza.** Kontroler 10 Gb/s w porcie 5 Gb/s działa jak 5 Gb/s.
- **UASP jest szybszy od starego trybu BOT**: ok. 400 zamiast 350 MB/s na USB 5 Gb/s. Muszą go obsługiwać kontroler, port i system (Windows od wersji 8).
- **Pendrive zwalnia w trakcie.** Ma mały szybki bufor, a po jego zapełnieniu prędkość zapisu mocno spada. Do gier lepszy jest SSD.
- **Temperatura.** Małe obudowy NVMe przy długim kopiowaniu mogą się przegrzać i zwolnić.
- **Kiedy USB wygrywa z internetem**, licząc oba kopiowania: powyżej ok. 25 MB/s przy łączu 100 Mb/s, 70 MB/s przy 300 Mb/s i 235 MB/s przy 1 Gb/s.

<sub>Źródła: [Forza Horizon 6](https://unplayed.gg/blog/forza-horizon-6-system-requirements), [pozostałe gry](https://datacenterdisk.com/steam-machine-ssd/how-much-storage), [klasy prędkości USB](https://www.anandtech.com/show/16942), [USB 2.0](https://linux-sunxi.org/USB/UAS), [UASP i BOT](https://industrialmonitordirect.com/blogs/knowledgebase/usb-30-vs-esata-external-hdd-interface-selection-guide). Wartości dla tanich pendrive'ów są orientacyjne.</sub>

<!-- /why -->

## Co robi

- Znajduje Epic Games Launcher i zainstalowane w nim gry, gdziekolwiek są. Działa z nowym launcherem (wersja Preview z października 2026) i ze starym.
- Dzieli grę na dwa lub więcej nośników, gdy nie mieści się na jednym. Dzieli też pojedyncze ogromne pliki. Nośniki można podłączyć razem albo po kolei.
- Na drugim komputerze rozpakowuje grę, zamyka launcher, dopisuje grę do jego listy i uruchamia go ponownie.
- Pokazuje postęp, szybkość odczytu i zapisu (Mb/s i Gb/s albo MB/s i GB/s), wolne miejsce i nazwy przelatujących plików. Kopiowanie można wstrzymać.
- Po skopiowaniu odczytuje nośnik i porównuje go z plikami gry bajt po bajcie, zanim go odłączysz. Paczkę można też sprawdzić później ikoną tarczy.
- Przy instalacji sprawdza sumę kontrolną każdego bloku. Przerwana instalacja nie zostawia zepsutej gry.
- Jeden plik `.exe` (ok. 9 MB), bez instalatora. Działa z FAT32, exFAT i NTFS.

![Postęp kopiowania](docs/copy-pl.png)

## Jak używać

1. **Pierwszy komputer:** uruchom `EpicCarryOn.exe`, zaznacz gry i nośniki, kliknij **Kopiuj na nośnik**.
2. **Drugi komputer:** podłącz nośnik i uruchom `EpicCarryOn.exe` z folderu `EpicCarryOn`, który na nim jest.
3. Wejdź w **Z nośnika** i kliknij **Zainstaluj**.

Wymagania: 64-bitowy Windows 10 lub 11 i Epic Games Launcher na obu komputerach.

Program nie ma podpisu cyfrowego, więc przy pierwszym uruchomieniu Windows SmartScreen może ostrzec: *Więcej informacji → Uruchom mimo to*.

## Gdy launcher nie pokazuje gry

Epic nie opisuje, jak launcher zapamiętuje zainstalowane gry, a nowy launcher wciąż się zmienia. Epic Carry On dodaje taki sam wpis, jaki robi sam launcher, sprawdza, czy został przyjęty, i mówi, gdy nie. Pliki są wtedy na miejscu, więc wystarczy dokończyć ręcznie: wejdź w **Bibliotekę**, wybierz grę, kliknij **Zainstaluj** i wskaż folder, w którym leży folder gry. Launcher wykryje pliki i je sprawdzi, zamiast pobierać całość.

Kopia listy launchera sprzed każdej zmiany zostaje w `%LOCALAPPDATA%\EpicCarryOn\backup`.

## Warto wiedzieć

- Epic Carry On kopiuje pliki, nie licencje. Konto na drugim komputerze musi mieć tę grę.
- Jeśli gra dostała aktualizację po skopiowaniu, launcher pobierze różnicę.
- Niektóre gry potrzebują składników systemu (Visual C++, DirectX, usługa anti-cheat), które launcher zwykle instaluje razem z grą. Jeśli przeniesiona gra się nie uruchamia, użyj w launcherze **Weryfikuj** albo uruchom instalatory z folderu gry.
- Paczka nie zawiera zapisów trzymanych poza folderem gry (zwykle są w chmurze Epic).
- Oryginał na pierwszym komputerze jest tylko odczytywany, nigdy zmieniany ani usuwany.
- Jeśli gra jest już na drugim komputerze, pliki o tych samych nazwach są podmieniane, a dodatkowe (np. mody) zostają. Podmienione pliki do 32 MB, które różniły się od nowych, trafiają do folderu `epic-carry-on-backup` obok gry. Gdy podmiana się nie uda, wraca poprzednia wersja, także po zaniku prądu.
- Żeby dodać grę, program kończy launcher, także gdy siedzi on przy zegarze. Pyta, jeśli launcher coś pobiera, i czeka, jeśli działa gra. Restart można wyłączyć.
- Z sieci program korzysta tylko po to, żeby pobrać okładki z serwerów Epic, spod adresów z katalogu launchera.

## Budowanie

Wystarczy [Go](https://go.dev) 1.25 lub nowsze:

```
go test ./...
go build -trimpath -ldflags "-s -w -H windowsgui -X main.Version=1.0.0" -o EpicCarryOn.exe .
```

Wypchnięcie tagu, np. `v1.0.0`, sprawia, że GitHub Actions buduje program i publikuje wydanie.

## Licencja

[GPL-3.0-or-later](LICENSE). Licencje bibliotek, czcionki Inter i ikon Lucide: [THIRD-PARTY-LICENSES.txt](THIRD-PARTY-LICENSES.txt).

Niezależny, nieoficjalny projekt, niezwiązany z Epic Games. Epic Games i Epic Games Launcher to znaki towarowe Epic Games, Inc. Gry na zrzutach ekranu są zmyślone.
