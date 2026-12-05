# Fit Klinci

Veb aplikacija za upis dece, prodaju mesečnih paketa i nedeljnu prijavu na treninge.
Zamenjuje dosadašnje rešenje na Google Sheets + Apps Script.

Ovo je **Faza 1 (osnova)**: model podataka, baza, prijava za trenera (admina),
podešavanja i automatsko pravljenje termina za nedelju. Portal za roditelje,
kupovina paketa, prijave na termine i obaveštenja dolaze u sledećim fazama.

## Šta je unutra

- **Baza:** SQLite, jedan fajl (`fitklinci.db`). Ne treba instalirati nikakav poseban server baze.
  Šema je pisana tako da se kasnije lako prebaci na PostgreSQL.
- **Prijava za trenera:** mejl + lozinka (lozinka se čuva kao bcrypt heš), sesija u kolačiću na 14 dana,
  zaštita od lažnih zahteva sa drugih sajtova (CSRF) i ograničenje na 10 pokušaja prijave u 15 minuta.
- **Podešavanja** (`/admin/podesavanja`): cena termina, kapacitet, dan do kog paket važi, dani i satnice treninga,
  trajanje, vreme otvaranja i zatvaranja prijave, upozorenje za uzrast, prekidač za obaveštenja roditeljima,
  podaci za uplatu.
- **Termini** (`/admin/termini`): pregled nedelje, dugme za pravljenje termina, otkazivanje i vraćanje
  pojedinačnog termina (praznik, bolovanje), dodavanje dodatnog termina.
- **Automatsko pravljenje termina:** aplikacija svakog minuta proveri da li je stigla nedelja u 20:00
  (ili vreme iz podešavanja) i tada napravi termine za narednu nedelju. Ako je server bio ugašen,
  uradi to čim se upali. Ponovno pokretanje nikad ne pravi duple termine i ne vraća termine koje je trener otkazao.
- Sva vremena se računaju po beogradskom vremenu (uključujući letnje/zimsko računanje), a u bazi se čuvaju u UTC.

## Pokretanje na svom računaru

1. Instalirajte Go (verzija 1.26 ili novija): <https://go.dev/dl/>
2. U folderu projekta pokrenite:

   ```sh
   FK_ADMIN_EMAIL=vas@mejl.rs FK_ADMIN_PASSWORD='neka-duga-lozinka' go run ./cmd/fitklinci
   ```

   Pri prvom pokretanju ovo pravi nalog za trenera sa tim mejlom i lozinkom (lozinka bar 10 znakova).
   Kasnije je dovoljno samo `go run ./cmd/fitklinci`.
3. Otvorite <http://localhost:8080/admin/prijava> i prijavite se.

### Korisne komande

| Komanda | Šta radi |
|---|---|
| `go run ./cmd/fitklinci` | pokreće aplikaciju |
| `go run ./cmd/fitklinci admin vas@mejl.rs` | pravi novog trenera ili menja lozinku (pita za lozinku) |
| `go run ./cmd/fitklinci generisi 2026-12-07` | odmah pravi termine za nedelju u kojoj je taj datum |
| `go test ./...` | pokreće automatske provere |
| `go build -o fitklinci ./cmd/fitklinci` | pravi jedan izvršni fajl za server |

### Podešavanja preko promenljivih okruženja

| Promenljiva | Podrazumevano | Značenje |
|---|---|---|
| `FK_DB` | `fitklinci.db` | putanja do fajla baze |
| `FK_ADDR` | `:8080` | adresa i port na kom aplikacija radi |
| `FK_ADMIN_EMAIL`, `FK_ADMIN_PASSWORD` | – | prvi trener, pravi se samo ako još nijedan ne postoji |
| `FK_SECURE_COOKIES` | – | staviti `1` kad sajt radi preko HTTPS-a |

**Rezervna kopija:** dovoljno je kopirati fajl `fitklinci.db` (dok aplikacija ne radi), ili
`sqlite3 fitklinci.db ".backup kopija.db"` dok radi. Automatski dnevni backup dolazi u kasnijoj fazi.

## Pretpostavke (otvorena pitanja iz specifikacije, poglavlje 13)

Ovo su privremene odluke da rad ne bi stajao. Sve se menja kasnije.

- **Cena termina:** stavljeno 1000 din, bez popusta. Promenite u podešavanjima.
- **Više trenera:** moguće je napraviti više admin naloga, svi imaju ista prava.
- **Otkazan termin (praznik):** trener ga otkazuje ručno na stranici Termini; ponovnim generisanjem se ne vraća.
  Šta se dešava sa prijavljenom decom (vraćanje termina u paket) rešava se u Fazi 3.
- **U isto vreme može postojati samo jedan termin** (jedna lokacija, jedan trener).
- **Promena kapaciteta ili rasporeda** važi za nedelje koje se prave posle promene; već napravljeni termini ostaju kakvi jesu.

## Struktura koda

```
cmd/fitklinci/          pokretanje servera i komande
internal/store/         otvaranje baze, migracije (migrations/*.sql), audit log
internal/settings/      podešavanja sa podrazumevanim vrednostima i proverom
internal/schedule/      pravljenje termina i prozora prijave za nedelju (+ testovi)
internal/auth/          admin nalozi, lozinke, sesije, ograničenje pokušaja
internal/web/           HTTP rute, HTML šabloni, CSS
```

Tehnologije: Go, `chi` (rute), `modernc.org/sqlite` (SQLite bez CGO), `goose` (migracije),
`html/template` (stranice se prave na serveru, rade brzo i na telefonu).
