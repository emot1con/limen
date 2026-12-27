# CI/CD

Pipeline GitHub Actions untuk Limen: uji, scan keamanan, publish image ke GHCR, lalu deploy lewat SSH ke VPS
Ubuntu 22.04 yang sudah menjalankan workload Docker lain. Deploy hanya menyentuh container aplikasi ini.

## Arsitektur

```mermaid
flowchart LR
  dev[push / PR] --> ci

  subgraph ci[ci.yml]
    direction TB
    Q[quality<br/>gofmt, mod tidy, vet,<br/>staticcheck, shellcheck]
    S[security.yml<br/>gitleaks, govulncheck, trivy,<br/>CodeQL, dependency review]
    U[unit<br/>-race + coverage gate]
    I[integration<br/>Postgres 15 + Redis 7<br/>migrations + coverage gate]
    B[build<br/>binary + image + /health smoke]
    Q & S & U & I & B --> G{{ci-passed}}
  end

  G -- hanya push ke main --> P[publish-image.yml<br/>build, Trivy, push GHCR<br/>SBOM + provenance, tag vN.M]
  P --> D[deploy.yml<br/>SSH ke VPS]

  subgraph vps[VPS Ubuntu 22.04]
    direction TB
    D --> L[flock]
    L --> C[container candidate<br/>tanpa port, cek /health]
    C --> M[backup + migrasi<br/>bila ada yang pending]
    M --> W[stop app, rename ke app-prev,<br/>start app baru]
    W -- sehat --> OK[selesai, app-prev disimpan]
    W -- gagal --> RB[rename app-prev kembali<br/>start, cek /health]
  end
  GHCR[(ghcr.io)] -. pull SHA .-> C
  P --> GHCR
```

Pull request tidak pernah mempublish atau men-deploy. `develop` menjalankan CI saja.

## File

| File | Isi |
|---|---|
| `.github/workflows/ci.yml` | Pipeline utama; memanggil workflow lain sesudah semua cek hijau |
| `.github/workflows/security.yml` | Gitleaks, govulncheck, Trivy (fs), CodeQL, dependency review. Juga jalan tiap Senin 03:17 UTC |
| `.github/workflows/publish-image.yml` | Build, scan Trivy, push GHCR, SBOM, tag versi |
| `.github/workflows/deploy.yml` | Deploy otomatis (dari CI) atau manual: deploy SHA tertentu / rollback |
| `deploy/scripts/deploy-vps.sh` | Logika deploy di VPS |
| `deploy/scripts/clone_container.py` | Mengkloning konfigurasi container lama ke image baru |
| `deploy/scripts/migrate.sh` | Menjalankan migrasi `*.up.sql` dengan tabel pencatat sendiri; mode `pending`, `apply`, `baseline`. CI memakai `schema_migrations` (sama dengan `make migrate-up`), deploy memakai `limen_schema_migrations` |
| `.github/scripts/check-coverage.sh` | Gate coverage |
| `.github/dependabot.yml` | Update mingguan untuk SHA action, `go.mod`, dan base image |

## Versi image

Image ditandai **SHA commit penuh** (identitas deploy) dan **`v1.N`** (nomor rilis yang naik satu setiap
publish). Tidak ada tag `latest`. VPS sekarang menjalankan `v1.9`, jadi publish pertama menjadi **`v1.10`**.
Nomor berikutnya diambil dari tag git `v1.*` tertinggi + 1, dan tag itu dibuat otomatis di commit yang dipublish.
Ubah `VERSION_PREFIX` (misal `v2.`) atau `VERSION_BASELINE` bila perlu pindah jalur versi.

## Secrets (Settings → Secrets and variables → Actions)

| Secret | Wajib | Isi |
|---|---|---|
| `VPS_HOST` | ya | `202.74.75.157` |
| `VPS_USER` | ya | `taktix` |
| `VPS_SSH_KEY` | ya | Private key ed25519 **khusus CI** (bukan `~/.ssh/taktix_vps` milik manusia) |
| `VPS_KNOWN_HOSTS` | ya | Baris `known_hosts` untuk host itu (lihat di bawah). Tanpa ini deploy menolak berjalan |
| `GHCR_TOKEN` | tidak | PAT classic `read:packages`, hanya bila token workflow tidak bisa menarik package private |
| `GITLEAKS_LICENSE` | tidak | Hanya untuk repo milik organisasi |

Simpan secret di environment **prod** (Settings → Environments) bila ingin approval manual sebelum deploy.

## Variables

| Variable | Default | Keterangan |
|---|---|---|
| `DEPLOY_PATH` | **wajib** | Path absolut di VPS, misal `/home/taktix/limen`. Tanpa `~` |
| `CONTAINER_NAME` | `app` | Container yang diganti |
| `APP_PORT` | `8070` | Port host `127.0.0.1:<port>` yang harus dipublish container itu. Dipakai sebagai pengaman salah target |
| `HEALTHCHECK_URL` | kosong | URL publik `/health` (opsional). Bila gagal, deploy di-rollback otomatis |
| `GHCR_IMAGE` | `ghcr.io/<owner>/<repo>` | Nama image tanpa tag |
| `POSTGRES_CONTAINER` | `postgres` | Container Postgres untuk backup dan migrasi |
| `VPS_PORT` | `22` | Port SSH |
| `GHCR_USER` | pemicu workflow | User untuk `docker login` di VPS |
| `COVERAGE_THRESHOLD` | `40` | Ambang coverage (persen) |
| `GO_VULNS_BLOCKING` | tidak diset | `true` = temuan kerentanan library Go memblokir pipeline (lihat "Temuan yang sudah ada") |
| `DISABLE_GHAS_CHECKS` | tidak diset | `true` = lewati CodeQL dan dependency review (repo private tanpa GitHub Advanced Security) |
| `VERSION_PREFIX`, `VERSION_BASELINE` | `v1.`, `9` | Penomoran versi |

Rekomendasi: aktifkan branch protection pada `main` dengan required check **All CI checks passed**.

## Persiapan VPS (manual, sekali saja)

Tidak ada konfigurasi SSH server atau firewall yang diubah.

1. **Prasyarat** (Ubuntu 22.04 sudah menyertakannya): `docker`, `python3`, `flock`, `curl`. User `taktix` harus bisa menjalankan `docker`.
2. **Key khusus CI**, dibuat di mesin Anda:
   ```sh
   ssh-keygen -t ed25519 -N '' -C 'github-actions limen deploy' -f limen-ci
   ssh-copy-id -i limen-ci.pub -o IdentityFile=~/.ssh/taktix_vps taktix@202.74.75.157
   ```
   Isi `limen-ci` (private) ke secret `VPS_SSH_KEY`, lalu hapus file lokalnya.
3. **known_hosts**: ambil dan **cocokkan fingerprint** dengan yang di server (`ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`):
   ```sh
   ssh-keyscan -t ed25519 202.74.75.157     # isi ke secret VPS_KNOWN_HOSTS
   ```
4. **Folder deploy**: `mkdir -p /home/taktix/limen` (atau folder compose yang sudah ada), set `DEPLOY_PATH` ke sana. Skrip hanya menulis di `releases/` dan `.cicd/`.
5. **Baseline migrasi (sekali, wajib)**. Di produksi `schema_migrations` sudah ada dengan kolom `version` bertipe angka (bukan format pipeline), dan `run-migrations.sh` tidak mencatat apa pun. Karena itu pipeline memakai tabel sendiri, **`limen_schema_migrations`**, dan menolak deploy sampai Anda menetapkan baseline. Tabel `schema_migrations` lama tidak disentuh.

   Pertama **verifikasi** bahwa database benar-benar sudah punya migrasi 1–15 (contoh: kolom dari migrasi 12–15):
   ```sh
   docker exec -i postgres sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"' <<'SQL'
   select table_name, column_name from information_schema.columns
   where (table_name = 'quizzes' and column_name in ('exam_type','remedial_quiz_id','class_id','score_released_at'))
      or (table_name = 'questions' and column_name = 'points')
   order by 1, 2;
   SQL
   ```
   Harus muncul 5 baris. Kolom `max_score` (000016) dan `absent_cutoff_time` (000017) **tidak boleh** ada; kalau ada, sesuaikan angka baseline di bawah.

   Lalu catat baseline (tidak menjalankan SQL apa pun, hanya mencatat):
   ```sh
   cd ~/limen/releases/<sha-terbaru>        # folder hasil upload deploy terakhir
   PSQL="docker exec -i postgres psql -U $(docker exec app printenv POSTGRES_USER) -d $(docker exec app printenv POSTGRES_DB)" \
   MIGRATIONS_DIR=~/limen/migrations MIGRATIONS_TABLE=limen_schema_migrations \
   deploy/scripts/migrate.sh baseline 000015
   ```
   Setelah itu deploy hanya menjalankan migrasi di atas 000015.
6. **Container `app` harus sudah ada** dan mempublish `127.0.0.1:8070`. Env `APP_PORT` di dalamnya (port internal) dipakai cek `/health`.
7. **Package GHCR**: setelah publish pertama, buka package → *Package settings* → pastikan repo ini punya akses *Read*. Jika `docker pull` di VPS ditolak, buat PAT `read:packages` dan simpan sebagai `GHCR_TOKEN`.
8. **Deploy pertama berpindah sumber image** dari `numpyh/limen` (Docker Hub) ke `ghcr.io/...`. Config container (env, volume, network) ikut terbawa.

### Jaringan Docker

Tidak ada network yang dibuat atau diubah. Container baru bergabung ke network yang sama dengan container lama, lengkap dengan alias-nya, sehingga `postgres` dan `redis` tetap terjangkau dengan nama yang sama.

### Environment aplikasi

Env **tidak disimpan di GitHub**. Setiap deploy menyalin env dari container yang sedang berjalan. Mengedit `.env` di VPS tidak mengubah container yang sudah jalan. Untuk mengubah konfigurasi (misal `ATTENDANCE_FROM_SCAN=true`):

```sh
umask 077
printf 'ATTENDANCE_FROM_SCAN=true\n' >> /home/taktix/limen/.cicd/env.override   # KEY=VALUE, harus chmod 600
```
lalu jalankan deploy lagi. Nilai di file ini menimpa atau menambah env hasil salinan. Nilai tetap terbawa di deploy berikutnya, karena container baru menjadi sumber salinan. Menghapus variabel harus dilakukan manual.

## Alur deploy

1. **Validasi**: secret dan variabel lengkap, SHA 40 karakter, SHA adalah leluhur `main`, host key ada di `VPS_KNOWN_HOSTS`.
2. **SSH** dengan `StrictHostKeyChecking=yes`. Folder `deploy/scripts` dan `migrations` commit itu dikirim ke `releases/<sha>/`.
3. Di VPS (`deploy-vps.sh`), di bawah `flock`:
   1. Pengaman: container `CONTAINER_NAME` harus ada dan mempublish `127.0.0.1:APP_PORT`; nama `*-prev` yang bukan buatan skrip ini ditolak.
   2. `docker login` ke GHCR memakai direktori config sementara (token lewat stdin, tidak ditulis ke `~/.docker`), `docker pull` image SHA, lalu cek label `org.opencontainers.image.revision` sama dengan SHA.
   3. **Migrasi dulu, sebelum container baru apa pun jalan**: file `*.sql` yang belum ada disalin ke `$DEPLOY_PATH/migrations` (mis. `~/limen/migrations`). File yang sudah ada **tidak ditimpa**; kalau isinya berbeda dari repo, hanya diberi peringatan. Bila ada migrasi pending, `pg_dump` dulu ke `.cicd/backups/` (5 terakhir disimpan), lalu terapkan berurutan, satu transaksi per file, berhenti di error pertama. Hanya `up`; `down` tidak pernah dijalankan otomatis.
   4. **Kandidat**: container `<nama>-candidate` dengan config yang sama, tanpa port, dites `/health` (Postgres dan Redis harus `ok`; endpoint ini selalu 200 jadi isinya yang diperiksa). Gagal → deploy berhenti, aplikasi lama tidak disentuh (migrasi yang sudah jalan bersifat kompatibel mundur).
   5. **Swap**: stop app lama, rename ke `<nama>-prev` (restart policy `no`, supaya tidak hidup sendiri setelah reboot), buat container baru dari konfigurasi lama + image baru, start, cek `/health` di dalam container dan di `127.0.0.1:APP_PORT`.
   6. Gagal → hapus container baru, rename `-prev` kembali, kembalikan restart policy, start, cek `/health` lagi.
4. **Cek eksternal** `HEALTHCHECK_URL` bila diisi. Gagal → rollback otomatis.
5. Ringkasan di tab Summary: SHA, versi, SHA sebelumnya, kode keluar (0 sukses, 1 gagal dan sudah dipulihkan, 2 gagal dan **rollback gagal**).

Yang dipertahankan dari container lama: env, volume dan bind mount, network beserta alias, port, restart policy, log config, label, user, batas resource. Entrypoint/Cmd yang di-override di container (berbeda dari image-nya) tidak dikenali: skrip menolak dan berhenti, tidak menebak.

### Downtime, jujur

Ini strategi **recreate**, bukan blue-green. Port `127.0.0.1:8070` hanya bisa dimiliki satu container, dan tidak ada reverse proxy yang bisa digeser dari repo ini. Ada jeda antara stop app lama dan app baru sehat: terukur **4,8 detik** di simulasi lokal (termasuk boot aplikasi); di produksi tergantung waktu boot dan stop. Kandidat mengurangi risiko deploy gagal, bukan jeda itu.

### Kompatibilitas database

Rollback mengembalikan **kode**, bukan skema. Karena itu migrasi harus kompatibel mundur: tambah kolom/tabel dengan default, jangan drop/rename kolom yang masih dibaca versi sebelumnya dalam rilis yang sama (pola expand → migrate → contract di rilis terpisah). Migrasi `000017` bersifat aditif. Backup pra-migrasi ada di `.cicd/backups/pre-<sha>-<waktu>.dump`.

## Rollback

- **Otomatis**: health check gagal saat deploy, atau `HEALTHCHECK_URL` gagal.
- **Manual, satu langkah**: Actions → Deploy → Run workflow → `action: rollback`. Menukar kembali container `<nama>-prev`. Container yang ditinggalkan menjadi `-prev`, jadi bisa dimajukan lagi dengan cara yang sama.
- **Versi lebih lama**: Run workflow → `action: deploy` dengan `sha` commit di `main` yang diinginkan (image-nya masih di GHCR).
- Rollback tidak membatalkan migrasi. Pemulihan data dari dump: `docker exec -i postgres pg_restore -U <user> -d <db> --clean --if-exists < file.dump` (keputusan manual).

## Pemecahan masalah

| Gejala | Penyebab / tindakan |
|---|---|
| `VPS_KNOWN_HOSTS has no entry` | Isi secret dengan output `ssh-keyscan` (untuk port bukan 22, tulis `[host]:port`) |
| `container 'app' not found` | `CONTAINER_NAME` salah, atau container belum ada: persiapan awal manual |
| `does not publish host port` | `APP_PORT` tidak sama dengan port host container itu |
| `cannot pull ...` / `registry login failed` | Package private tanpa akses untuk repo ini; set `GHCR_TOKEN` + `GHCR_USER` |
| `another deploy is running` | Deploy lain sedang jalan. Lock bebas otomatis saat proses selesai |
| `candidate failed its health check` | Aplikasi lama aman. Lihat 60 baris log yang dicetak; biasanya env/DB/Redis |
| `must not be readable by group/others` | `chmod 600 .cicd/env.override` |
| `a container named <nama>-prev exists but was not created by this tool` | Ada container lain dengan nama itu; ganti namanya, skrip tidak mau menghapusnya |
| Exit code 2 | Rollback ikut gagal. Di VPS: `docker ps -a`, container `<nama>-prev` berisi versi sebelumnya; `docker rename` dan `docker start` manual |
| Jangan jalankan `docker compose up` untuk service `app` | Bila `app` dulu dibuat oleh compose, compose akan menimpa dengan image di file compose (versi lama) |

## Menjalankan uji secara lokal

```sh
make test                # unit test dengan -race; tes database di-skip
make test-integration    # Postgres 15.15 sementara via Docker, migrasi, semua tes + coverage.out
go tool cover -func=coverage.out | tail -1

gofmt -l cmd internal && go mod tidy -diff && go vet ./... \
  && go run honnef.co/go/tools/cmd/staticcheck@v0.7.0 ./...
shellcheck -S warning deploy/scripts/*.sh .github/scripts/*.sh
docker run --rm -v "$PWD:/repo:ro,z" -w /repo rhysd/actionlint:latest      # validasi workflow
```

## Catatan keamanan

- Semua action dipin ke SHA commit; Dependabot memperbaruinya mingguan.
- Izin `GITHUB_TOKEN` per job minimum. `packages: write` dan `contents: write` hanya ada di job publish; keduanya tidak ada untuk pull request.
- Job integrasi memakai kredensial sementara yang hanya hidup di runner dan tidak memakai secret repo.
- SSH: host key diverifikasi, key hanya di disk runner selama job dan dihapus di akhir.
- Token registry dikirim lewat stdin, disimpan di direktori config sementara, dan dihapus. Tidak disimpan ke `~/.docker` VPS.
- Akses `docker` setara akses root di VPS. Pakai key khusus CI (bukan key manusia), dan pertimbangkan pembatasan `from="<ip>"`/`restrict` di `authorized_keys` bila IP runner bisa dipastikan.
- Skrip VPS tidak pernah memakai `compose down`, `system prune`, atau `rm -f` pada container yang bukan buatannya, dan tidak menyentuh volume Postgres/Redis.

## Temuan yang sudah ada saat pipeline ini dibuat

Dua scan menemukan kerentanan yang bukan disebabkan pipeline, tetapi menentukan apakah gate bisa dibuat memblokir:

- **`govulncheck` melaporkan 16+ kerentanan yang dapat dijangkau kode.** Sebagian besar ada di library standar Go 1.25.10 dan baru diperbaiki di **Go 1.26.x** (net/http, crypto/tls, crypto/x509, mime/multipart, net/textproto). Sisanya ada di modul yang bisa dinaikkan: `golang.org/x/net` (≥ v0.64), `golang.org/x/text` (≥ v0.41), `go.opentelemetry.io/otel` (≥ v1.47).
- **Trivy pada image** menemukan 35 temuan di binary Go (2 CRITICAL), dengan sumber yang sama, dan 3 HIGH di paket Alpine (sudah ditangani dengan `apk upgrade` di Dockerfile).

Karena itu temuan library Go **dilaporkan tetapi belum memblokir**. Bila memblokir sejak awal, tidak ada deploy yang bisa lolos sebelum Go dinaikkan. Setelah `go.mod` dan versi Go diperbarui, set variable `GO_VULNS_BLOCKING=true` untuk menjadikannya gate.

Coverage seluruh repo sekitar 41% (unit) dan 44% (dengan tes integrasi) karena kode lama belum bertes, sehingga default `COVERAGE_THRESHOLD` adalah 40. Untuk kode absensi baru coverage lebih dari 90%.
