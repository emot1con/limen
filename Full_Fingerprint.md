Planning integrasi fingerprint untuk limen
Scan di gerbang otomatis tercatat sebagai absensi harian
Untuk tim backend dan frontend. Revisi 3 (opsi B), 27 Desember 2026
Menggantikan revisi 2 (opsi A, hanya identifikasi). Disusun setelah membaca kode limen (main, fca34e4), limen-frontend
(main, fdcc326), dan fingerprint-service-rewrite (server-limen, 2b42a8e). Kode belum dijalankan bersama perangkat
keras. Bagian 7 untuk tim backend, bagian 8 untuk tim frontend.


1. Ringkasan dan keputusan
    Absen harian: siswa menempelkan jari di gerbang. Sistem mengenali siswanya, menghitung status, lalu
    menyimpannya. Admin tidak memilih nama.
    Pendaftaran: admin memilih siswa satu kali saja, saat mendaftarkan sidik jarinya lewat USB.
    Status: dihitung dari jam masuk pertama sekolah dan toleransi terlambat. Izin, sakit, dan koreksi diisi orang.
    Kondisi backend: tabel dan kode akses data absensi sudah ada, tetapi belum dipakai. Pekerjaan utamanya
    menyambungkan bagian itu ke hasil scan.

 Kode          Keputusan                                        Dampak

 K1            Registrasi lewat browser + Web Serial            Tetap dari revisi 2. Memakai endpoint enroll yang sudah ada.

 K2            Gerbang memakai X-Device-Key lewat               Sekarang wajib selesai lebih dulu. Tanpa ini siapa pun bisa
               HTTPS                                            mengirim absen, dan tabel event mewajibkan device_id.

 K3            Opsi B: scan mencatat absensi (sebelumnya        Backend menulis ke attendance_events dan
               opsi A)                                          attendance_records.

 K4            Backend dan frontend di cloud, gerbang di WiFi   Tetap. HTTPS wajib di firmware gerbang.
               sekolah

 K5            Acuan status adalah jam masuk pertama            Memakai first_entry_time dan
               sekolah                                          late_tolerance_minutes yang sudah ada di
                                                                school_settings.


 Termasuk                                                         Tidak termasuk

 Hadir dan Terlambat otomatis dari scan                           Absen per jam pelajaran oleh guru (B016)

 Alpa otomatis setelah jam tutup                                  Scan pulang

 Izin, sakit, dan koreksi lewat web                               Jam masuk berbeda per kelas

 Registrasi, lihat, dan hapus sidik jari                          Registrasi tanpa komputer admin

 Live scan dan rekap harian                                       Absensi guru


  Beberapa aturan masih usulan. Yang sudah diputuskan adalah K3 dan K5. Jam tutup, siapa yang
  mengoreksi, dan scan pulang memakai usulan bawaan yang ditandai di bagian 12. Semuanya bisa diubah
  sebelum dikerjakan.




Planning integrasi fingerprint, revisi 3 (opsi B)                                                                Halaman 1 dari 14
2. Arsitektur
   Meja admin dan guru                                                      Cloud
                                                          HTTPS + sesi
                                                          rekap, koreksi,
                                                             live scan
                       Browser
                 admin, guru, siswa
                                                                                                            capture           Layanan .NET
                                                                                                                            SourceAFIS
                                Web Serial (USB)                                                                          template + cocok



                  ESP32 + R503                                                      Backend limen                                      template
                  stasiun registrasi                                                   Go + Gin

                                                                                  Sesi + CSRF (web)          log +
                                                                                X-Device-Key (gerbang)      absensi           PostgreSQL
                                                                                   Gateway ke .NET                             template, log,
                                                                                 Catat absensi (baru)                             absensi
                                                                                    Job Alpa (baru)
   Gerbang sekolah
                                                            HTTPS +                  SSE live scan
                                                          X-Device-Key
                                                             capture
                  ESP32 + R503
                     gerbang
                  LCD dan speaker
                                                                                                            opsional
                                                          nama + status                                                           Redis
                                                                                                                               pub/sub SSE


          WiFi sekolah: koneksi keluar saja




Gambar 1. Panah dari perangkat selalu koneksi keluar. Backend tidak pernah memulai koneksi ke ESP32.

                                         ESP32 meja admin (registrasi)                      ESP32 gerbang (absen)

 Dipakai                                 Sekali per siswa                                   Setiap hari

 Pilih nama siswa                        Ya, oleh admin                                     Tidak, dikenali dari sidik jari

 Koneksi                                 USB ke komputer admin                              WiFi sekolah ke internet

 Endpoint                                POST /fingerprint/enroll/raw                       POST /fingerprint/identify

 Autentikasi                             Cookie sesi admin + CSRF                           X-Device-Key

 Browser harus                           Ya                                                 Tidak
 terbuka




Planning integrasi fingerprint, revisi 3 (opsi B)                                                                                      Halaman 2 dari 14
3. Alur registrasi sidik jari




Gambar 2. Satu putaran capture, diulang sampai 3 template. Garis putus-putus adalah balasan, kotak kuning proses internal.

1. Admin memilih siswa, menekan Hubungkan perangkat, lalu memilih port USB.
2. Admin menekan Mulai. Browser mengirim CAPTURE, siswa menempelkan jari, ESP32 membalas satu frame
   (bagian 6).
3. Browser memeriksa CRC, lalu mengirim 18.432 byte ke POST /api/v1/fingerprint/enroll/raw?
   externalUserId=<uuid> dengan Content-Type: application/octet-stream.
4. Diulang sampai 3 template. Template ke-4 menggantikan yang paling lama.
5. Admin memastikan jari dikenali dengan satu scan di gerbang. Selama masa uji
   (ATTENDANCE_FROM_SCAN=false), scan ini tidak mencatat absen. Setelah saklar dinyalakan, scan uji dihitung
   sebagai absen hari itu.

externalUserId adalah UUID users.id, bukan NIS atau NIP. Gambar sidik jari hanya boleh ada sesaat di memori
browser: jangan disimpan atau dicatat di log.




Planning integrasi fingerprint, revisi 3 (opsi B)                                                                      Halaman 3 dari 14
4. Alur scan di gerbang
        ESP32 gerbang
                                                       Backend limen                            Layanan .NET                      PostgreSQL
            WiFi sekolah


            Jari ditempel,
            ambil gambar
                                     POST identify
                                     X-Device-Key


                                                      Cek kunci perangkat,
                                                        catat jam server

                                                                             Teruskan capture


                                                                                                Cocokkan dengan
                                                                                                 semua template


                                                                         matched, externalUserId


                                                     Baru: hitung status dari
                                                     jam masuk + toleransi


                                                                                  Baru: simpan event + absensi (satu transaksi)


                                                                                        tersimpan, atau sudah ada hari ini


                                                                                            simpan log identifications


                                                     Kirim ke live scan (SSE)


                               200: nama + attendance


       Tampil di LCD, bunyi


Gambar 3. Satu scan di gerbang. Langkah bertanda "Baru" adalah tambahan di revisi 3.

    Jam yang dipakai adalah jam server saat request diterima, sebelum pencocokan. Jam ESP32 tidak dipakai
    agar tidak bisa meleset.
    Hanya scan pertama yang menentukan status. Scan berikutnya di hari yang sama tetap tercatat sebagai log,
    dan layar menampilkan "Sudah absen".
    Jari tidak dikenal hanya masuk log identifications.
    Gagal menyimpan harus terlihat di gerbang. Nama yang dikenali tidak boleh ditampilkan sebagai berhasil
    absen bila datanya tidak tersimpan.
    Jaringan putus: scan tidak tersimpan dan siswa mengulang. Bila tetap gagal, admin atau wali kelas
    mengisinya lewat web.




Planning integrasi fingerprint, revisi 3 (opsi B)                                                                                      Halaman 4 dari 14
5. Aturan status kehadiran


                 07.00          07.15                                                                                15.00

               Hadir                                              Terlambat

           jam masuk            batas toleransi                                                jam tutup: belum scan = Alpa



Gambar 4. Contoh dengan jam masuk 07.00, toleransi 15 menit, dan jam tutup 15.00. Nilai awal toleransi di backend adalah 0 menit.

 Kejadian                                           Status               Aturan

 Scan sampai batas toleransi                        hadir                Tepat 07.15.00 masih hadir

 Scan setelah batas toleransi                       terlambat            late_minutes dihitung dari jam masuk. Scan 07.20
                                                                         = 20 menit

 Belum scan saat jam tutup                          alpa                 Diisi job, check_in_at kosong

 Izin atau sakit                                    izin, sakit          Diisi admin atau wali kelas, source = manual

 Siswa berstatus izin ternyata datang dan           Tetap                check_in_at diisi, status diubah lewat koreksi bila
 scan                                                                    perlu

 Scan setelah jam tutup                             Tetap alpa           Hanya tercatat sebagai event

 Hari libur atau tidak ada jadwal pelajaran         Tidak ada            Scan hanya tercatat sebagai event, job tidak berjalan

 Akun tidak aktif, atau pengguna bukan              Tidak ada            Hanya masuk log identifications
 siswa

 Jam masuk diubah admin                             Data lama tetap      Hanya berlaku untuk scan berikutnya

Tanggal absensi dihitung dalam WIB (Asia/Jakarta). Satu siswa hanya punya satu catatan per tanggal; database
sudah menjaganya dengan indeks unik.

  Absen gerbang berbeda dari absen kelas. Gerbang membuktikan siswa datang ke sekolah. Absen per
  pelajaran (H, I, S, A, D) tetap diisi guru dan membutuhkan endpoint terpisah (B016). Status Dispen hanya ada
  di absen kelas.




Planning integrasi fingerprint, revisi 3 (opsi B)                                                                         Halaman 5 dari 14
6. Protokol serial stasiun registrasi (usulan)
Tidak berubah dari revisi 2. Firmware saat ini belum bisa mengirim gambar utuh lewat USB, jadi build stasiun
memerlukan protokol berikut.




Gambar 5. Format frame balasan. Firmware dan frontend harus memakai definisi yang sama.

 Kode status                     Arti                                                  Tindakan browser

 0x00                            Sukses, payload 18.432 byte valid                     Cek CRC, lalu unggah

 0x01                            Tidak ada jari sampai batas waktu (usulan 15 detik)   Tampilkan pesan, izinkan ulang

 0x02                            Sensor gagal membaca atau mengirim gambar             Tampilkan galat, sarankan cek kabel

 0x03                            Perintah tidak dikenal                                Tampilkan galat versi firmware

    Pesan debug dimatikan di build stasiun agar tidak merusak aliran biner.
    Bila LEN bukan 18.432 atau CRC salah, coba ulang otomatis satu kali, lalu tampilkan galat.
    Batas waktu total satu capture tidak boleh kurang dari 15 detik.




Planning integrasi fingerprint, revisi 3 (opsi B)                                                                        Halaman 6 dari 14
7. Backend (BE)
7.1 Kondisi kode sekarang
 Bagian                                             Kondisi        Keterangan

 POST /fingerprint/identify                         Jalan          Mencocokkan, menambah nama, menyimpan log.
                                                                   Tanpa autentikasi dan tidak mencatat absensi

 enroll/raw, latest, stream                         Jalan          Khusus admin

 Tabel attendance_events,                           Ada, kosong    Repository-nya ada, tetapi tidak dipanggil dari mana
 attendance_records,                                               pun
 attendance_corrections

 GET, PUT /settings/school                          Jalan          Nilainya belum dipakai menghitung apa pun

 GET /reports/attendance                            Jalan          Membaca attendance_records, jadi otomatis
                                                                   terisi setelah B13

 /attendance/*                                      Hanya di       Rute dan handler belum ada
                                                    openapi.yaml

 Kunci perangkat                                    Sebagian       POST /devices membuat kunci dan menyimpan
                                                                   hash SHA-256, tetapi belum ada yang
                                                                   memeriksanya

 Job terjadwal, hari libur                          Belum ada      Diperlukan untuk Alpa


7.2 Perubahan pada identify
Pencatatan disisipkan di fingerprint.UseCase.Identify, setelah enrich dan sebelum store.Record, supaya
hasil absensi ikut terkirim ke log dan SSE.
1. Middleware memeriksa X-Device-Key: hash SHA-256, cari di devices.credential_ref, pastikan is_active.
   Simpan device_id dan waktu terima di konteks. Perbarui last_seen_at.
2. Setelah cocok, pastikan pengguna aktif dan punya baris di students.
3. Tentukan tanggal WIB dan status sesuai bagian 5.
4. Dalam satu transaksi: tambah attendance_events (check_in), lalu tambah attendance_records dengan ON
   CONFLICT (subject_user_id, attendance_date) DO NOTHING.
5. Bila catatan sudah ada, jangan ubah statusnya. Isi check_in_at hanya bila masih kosong dan source =
   manual.
6. Tambahkan objek attendance ke response.

attendance_events.identifier wajib diisi. Usulan: pakai externalUserId. Tabel biometric_identities tidak
dipakai karena relasi jari ke pengguna sudah ada di fingerprint_subjects.

  {
      "data": {
         "success": true, "matched": true, "score": 62.4,
         "externalUserId": "<uuid>", "fullName": "Aulia Rahman",
         "scanId": 128, "timestamp": "2026-12-28T00:05:12Z",
         "attendance": {
           "recorded": true, "duplicate": false, "status": "hadir",
           "date": "2026-12-28", "checkInAt": "2026-12-28T00:05:12Z",
           "lateMinutes": 0, "reason": null
         }
      },
      "meta": { "requestId": "..." }
  }


Bila tidak tercatat, recorded bernilai false dan reason berisi salah satu: ALREADY_RECORDED (dengan duplicate:
true), NON_SCHOOL_DAY, AFTER_CUTOFF, NOT_STUDENT, USER_INACTIVE, DISABLED, atau SAVE_FAILED. Bila jari
tidak cocok, attendance bernilai null.



Planning integrasi fingerprint, revisi 3 (opsi B)                                                          Halaman 7 dari 14
7.3 Migrasi database

  ALTER TABLE school_settings
    ADD COLUMN absent_cutoff_time time NOT NULL DEFAULT '15:00';

  CREATE TABLE school_holidays (
     holiday_date date PRIMARY KEY,
     name         text NOT NULL,
     created_by   uuid REFERENCES users(id),
     created_at   timestamptz NOT NULL DEFAULT now()
  );

  CREATE INDEX ON devices (credential_ref) WHERE deleted_at IS NULL;


Hari sekolah = hari yang punya jadwal pelajaran di tabel schedules dan tidak ada di school_holidays. Dengan
begitu tidak perlu pengaturan hari terpisah.
Indeks unik attendance_records tidak mengecualikan baris yang dihapus lunak. Jangan hapus lunak catatan
absensi; ubah statusnya lewat koreksi.

7.4 Job Alpa
    Berjalan setelah absent_cutoff_time pada hari sekolah.
    Menambah alpa untuk siswa aktif yang punya kelas dan belum punya catatan hari itu, juga dengan ON
    CONFLICT DO NOTHING, sehingga aman dijalankan dua kali.
    Bila ada lebih dari satu instance, pakai pg_try_advisory_lock agar hanya satu yang bekerja.
    Bila server mati saat jam tutup, job mengejar hari yang terlewat ketika menyala, mulai dari tanggal fitur
    diaktifkan.
    Bila gerbang tidak mengirim satu scan pun hari itu, job berhenti dan mencatat peringatan. Ini mencegah seluruh
    siswa menjadi Alpa karena alat atau internet mati.
    source diisi device dan check_in_at kosong.

7.5 Kontrak API
Semua path diawali /api/v1. Bentuk endpoint /attendance/* mengikuti openapi.yaml yang sudah ada.

 Endpoint                                           Akses                         Status dan isi

 POST /fingerprint/identify                         X-Device-Key                  Diubah. Tambah attendance

 GET /attendance/records                            Guru dan admin; siswa         Baru. Filter date, dateFrom, dateTo,
                                                    hanya miliknya                classId, subjectUserId, status,
                                                                                  halaman

 GET /attendance/records/:recordId                  Sama                          Baru. Catatan, event, dan koreksi

 PUT                                                Admin, wali kelas siswa itu   Baru. Body status, note. Hanya untuk
 /attendance/records/:userId/:date                                                yang belum tercatat; selain itu 409

 GET /attendance/corrections                        Admin, wali kelas             Baru. Filter status

 POST /attendance/corrections                       Admin, wali kelas             Baru. attendanceRecordId,
                                                                                  newStatus, reason

 POST                                               Admin                         Baru. Mengubah status resmi, source =
 /attendance/corrections/:id/approve                                              correction

 POST                                               Admin                         Baru. reviewNote wajib
 /attendance/corrections/:id/reject

 GET, PUT /settings/school                          Admin                         Diubah. Tambah absentCutoffTime

 GET, POST /school-holidays, DELETE                 Admin                         Baru
 /school-holidays/:date




Planning integrasi fingerprint, revisi 3 (opsi B)                                                              Halaman 8 dari 14
 Endpoint                                                Akses                        Status dan isi

 GET, POST /devices, PUT /devices/:id                    Admin                        Sudah ada. deviceKey hanya muncul
                                                                                      saat dibuat

 POST /devices/:id/rotate-key                            Admin                        Baru. PUT yang ada tidak bisa
                                                                                      mengganti kunci

 GET /fingerprint/subjects/:userId                       Admin                        Baru. Jumlah dan waktu template

 DELETE /fingerprint/templates/:id                       Admin                        Baru

 GET /reports/attendance                                 Sudah login                  Sudah ada. Batasi siswa ke datanya
                                                                                      sendiri; sekarang tidak ada
                                                                                      pemeriksaan pemilik

POST /attendance/ingest di openapi.yaml tidak dibuat, karena gerbang mengirim gambar lewat identify.
Hapus dari dokumen agar tidak membingungkan.
Wali kelas ditentukan dari classes.homeroom_teacher_user_id, bukan hanya dari role guru_wali.

7.6 Tugas backend
 #             Tugas                                                                                   Ukuran         Selesai

 B1            Middleware X-Device-Key untuk identify, cari perangkat dari hash kunci, perbarui        M              []
               last_seen_at, tutup akses anonim, batasi laju per perangkat

 B13           Use case absensi: hitung status, transaksi event + catatan, objek attendance di         L              []
               response dan SSE

 B14           Migrasi 7.3, absentCutoffTime di settings, CRUD hari libur                              M              []

 B15           Job Alpa sesuai 7.4                                                                     M              []

 B16           GET /attendance/records dan detail, dengan nama siswa, kelas, dan paginasi              M              []

 B17           PUT /attendance/records/:userId/:date dengan cek wali kelas                             M              []

 B18           Koreksi: ajukan, daftar, setujui, tolak; tulis audit_logs                               M              []

 B19           Batasi GET /reports/attendance untuk siswa ke datanya sendiri                           S              []

 B20           Saklar ATTENDANCE_FROM_SCAN (env), bawaan false sampai kalibrasi selesai                S              []

 B4            Lihat dan hapus template per user                                                       M              []

 B5            Teruskan error.code dari layanan .NET, bukan UPSTREAM_ERROR generik                     S              []

 B7            Selaraskan openapi.yaml: path fingerprint, autentikasi, hapus ingest                    S              []

 B9            SSE lewat Redis pub/sub bila backend lebih dari satu instance                           M              []

 B10           Header X-Accel-Buffering: no di SSE                                                     S              []

 B12           POST /devices/:id/rotate-key                                                            S              []

 B11           Opsional: tolak enroll bila jari sudah cocok dengan user lain                           M              []




Planning integrasi fingerprint, revisi 3 (opsi B)                                                                 Halaman 9 dari 14
8. Frontend (FE)
8.1 Kondisi kode sekarang
    src/lib/api.ts sudah menangani cookie, CSRF, pembuka {data, meta}, dan galat. F1 dari revisi 2 hampir
    selesai.
    /fingerprint/stream sudah dikecualikan dari pembuka {data, meta}, tetapi belum ada yang memakainya.
    Kartu Absensi hari ini di dashboard siswa sudah membaca GET /reports/attendance dan mengenal Hadir,
    Terlambat, Izin, Sakit, Alpa. Kartu ini terisi sendiri setelah B13.
    Belum ada halaman fingerprint, perangkat, pengaturan jam, rekap harian, atau koreksi.
    Aplikasi memanggil API lewat origin yang sama (proxy Vite saat dev, rewrite vercel.json di produksi). Jangan
    mengarahkan browser langsung ke domain API.

8.2 Halaman
 Route                                              Akses                         Isi

 /admin/fingerprint                                 Admin                         Live scan: nama, jam, status Hadir atau Terlambat, jari
                                                                                  tidak dikenal, badge koneksi

 /admin/fingerprint/regi                            Admin                         Pilih siswa, hubungkan alat, ambil 3 kali, lihat dan hapus
 strasi                                                                           sidik jari

 /admin/perangkat                                   Admin                         Daftar gerbang, terakhir terhubung, tambah, ubah,
                                                                                  nonaktifkan, ganti kunci

 /admin/pengaturan-                                 Admin                         Jam masuk, toleransi, jam tutup, hari libur
 absensi

 /kehadiran                                         Admin, wali kelas, guru BK    Rekap harian per kelas, ringkasan jumlah per status, isi
                                                                                  izin atau sakit

 /kehadiran/koreksi                                 Admin, wali kelas             Ajukan koreksi; admin menyetujui atau menolak

 /dashboard (siswa)                                 Siswa                         Kartu yang sudah ada, tanpa perubahan wajib

Halaman /kehadiran sekaligus menjadi dasar rekap absen wali kelas dan guru BK di Figma. Bila hanya punya
role BK, tampilannya baca saja.

8.3 Perilaku yang perlu ditampilkan
 Keadaan                                                    Tampilan

 Belum ada catatan, sebelum jam tutup                       "Belum absen", bukan "Alpa"

 Terlambat                                                  "Terlambat 20 menit", dengan jam scan

 Isi izin ditolak karena sudah tercatat                     Arahkan ke "Ajukan koreksi"
 (409)

 Koreksi menunggu                                           Status lama tetap tampil, dengan tanda "Koreksi menunggu persetujuan"

 Kunci perangkat baru                                       Tampil satu kali dengan tombol salin. Jangan disimpan di state global atau log

 SSE terputus                                               Badge "Menyambung ulang". Setelah tersambung, muat ulang data hari ini
                                                            agar tidak ada yang terlewat

 Browser tidak mendukung Web Serial                         "Registrasi membutuhkan Chrome atau Edge di komputer"

Label "Hasil identifikasi, bukan catatan absensi" dari revisi 2 dihapus. Selama reason = DISABLED, tampilkan
"Mode uji, absensi belum dicatat".




Planning integrasi fingerprint, revisi 3 (opsi B)                                                                               Halaman 10 dari 14
8.4 Status UI registrasi




Gambar 6. State untuk useEnrollment. Untuk pengujian tanpa perangkat keras, pakai MockSerialDevice.

     Perangkat dicabut di tengah proses: tampilkan galat dan kembali ke Belum terhubung.
     Halaman ditutup atau berpindah: hentikan pembacaan dan tutup port.

8.5 Struktur dan aturan repo
     Kode baru di src/features/fingerprint/ (scan, registrasi, perangkat) dan src/features/kehadiran/
     (rekap, koreksi, pengaturan). Fitur absensi yang ada tetap untuk absen kelas.
     Hanya features/*/api.ts yang memanggil backend. EventSource juga dibungkus di sana.
     Respons divalidasi dengan Zod seperti fitur lain.
     Halaman admin memakai AdminGuard. /kehadiran memerlukan guard baru untuk admin, guru_wali, guru_bk,
     dan masuk ke matriks routes.access.test.tsx.
     src/lib/api.ts berstatus core, jadi perubahan F1 perlu persetujuan pengarah lebih dulu.

  Logger mencatat isi request. Di mode development, api.ts mencatat config.data setiap request.
  Unggahan sidik jari harus dikecualikan sebelum F8 dikerjakan.


8.6 Tugas frontend
 #             Tugas                                                                                  Ukuran      Selesai

 F1            src/lib/api.ts: izinkan unggah octet-stream, jangan catat isi biner di log             S           []

 F2            Tipe dan skema Zod: scan dengan attendance, catatan, koreksi, perangkat,               S           []
               pengaturan

 F14           Halaman pengaturan absensi: jam masuk, toleransi, jam tutup, hari libur                M           []

 F15           Halaman perangkat dan dialog kunci sekali tampil                                       M           []

 F3,           useLatestScan dan useScanStream: isi awal, EventSource, status koneksi, cegah          M           []
 F4            duplikat dari scanId + timestamp

 F5            Halaman live scan dengan status kehadiran                                              M           []

 F16           Halaman /kehadiran: filter tanggal dan kelas, ringkasan, daftar, isi izin atau sakit   L           []

 F17           Halaman koreksi: ajukan, setujui, tolak                                                M           []

 F6            Route, guard, menu admin dan wali kelas, matriks akses                                 S           []

 F7            serialDevice.ts: buka port, kirim perintah, baca 18.441 byte, cek CRC, batas waktu,    L           []
               versi mock

 F8            useEnrollment: state Gambar 6, ambil lalu unggah 3 kali                                M           []




Planning integrasi fingerprint, revisi 3 (opsi B)                                                              Halaman 11 dari 14
 #             Tugas                                                                                        Ukuran      Selesai

 F9–           Pemilih siswa, panel registrasi, daftar sidik jari, halaman registrasi                       M           []
 12

 F18           Smoke test tiap halaman, perbarui docs/features/ dan docs/backlog.md                         M           []



9. Firmware ESP32
 #             Tugas                                                                                        Ukuran      Selesai

 E1            Gerbang: satu URL HTTPS dan header X-Device-Key, hapus mode enroll dan                       S           []
               SERVER_ENROLL_URL

 E4            Gerbang: TLS dengan root CA dan sinkronisasi NTP. Uji sisa heap                              M           []

 E7            Gerbang: hapus WebSocket server dan WEBSOCKET_TOKEN                                          S           []

 E9            Gerbang: baca attendance dari response, tampilkan di LCD dan speaker. Pinnya                 M           []
               sudah disiapkan (LCD I2C, DFPlayer), kodenya belum ada. Teks di bawah
               mengasumsikan LCD 16x2. Sekarang wajib, karena siswa perlu tahu absennya
               tersimpan

 E8            Gerbang: ulangi otomatis saat jaringan gagal                                                 S           []

 E6            Stasiun registrasi: protokol bagian 6                                                        L           []


 Response                                                 LCD baris 1                         LCD baris 2

 recorded, hadir                                          Nama siswa                          Hadir 06.52

 recorded, terlambat                                      Nama siswa                          Terlambat 20 mnt

 ALREADY_RECORDED                                         Nama siswa                          Sudah absen

 Tidak cocok                                              Tidak dikenal                       Coba lagi

 SAVE_FAILED, 5xx, atau jaringan putus                    Gagal tersimpan                     Coba lagi

 Alasan lain                                              Nama siswa                          Tidak dicatat



10. Urutan kerja, uji, dan kriteria selesai
 Fase          Backend                                     Frontend dan firmware                    Prasyarat

 1             B1, B14, B20, B7                            F1, F2, F6, F14, F15, E1, E4, E7         -

 2             B13, B16, B19, B10                          F3 sampai F5, E9, E8                     Fase 1

 3             B4, B5                                      F7 sampai F12, E6                        Fase 1

 4             B15, B17, B18                               F16, F17                                 Fase 2

 5             Uji, kalibrasi, lalu nyalakan               F18, uji di perangkat nyata              Fase 1 sampai 4
               ATTENDANCE_FROM_SCAN

 6             Opsional: B9, B11, B12, notifikasi ke       Halaman notifikasi                       Fase 5
               wali

Frontend bisa mulai sebelum backend selesai dengan handler MSW yang mengikuti kontrak di bagian 7.
Uji yang wajib ada
1. Batas waktu: tepat jam masuk, tepat batas toleransi, satu detik setelahnya, dan setelah jam tutup.
2. Dua scan bersamaan untuk siswa yang sama menghasilkan satu catatan.
3. Izin diisi lebih dulu, lalu siswa scan: status tidak berubah.
4. Job Alpa dijalankan dua kali, pada hari libur, dan saat tidak ada scan sama sekali.




Planning integrasi fingerprint, revisi 3 (opsi B)                                                                    Halaman 12 dari 14
5. Kunci perangkat salah, perangkat nonaktif, layanan .NET mati, dan database gagal menyimpan.
6. Wali kelas tidak bisa mengubah siswa kelas lain, dan siswa tidak bisa membaca data siswa lain.
7. Daftar di stasiun lalu scan di gerbang dengan beberapa siswa, untuk menentukan ambang kecocokan.

Kriteria selesai
     Siswa menempelkan jari, layar gerbang menampilkan nama dan statusnya, dan status yang sama muncul di
     dashboard siswa dan halaman kehadiran.
     Setelah jam tutup, siswa yang tidak scan tercatat Alpa, kecuali hari libur.
     Wali kelas bisa mengisi izin dan sakit untuk kelasnya, dan admin bisa menyetujui koreksi.
     Request ke identify tanpa kunci perangkat yang sah ditolak.
     Tidak ada kunci perangkat atau data biometrik di bundle, log, atau penyimpanan browser.


11. Risiko
 Risiko                                                   Tindakan

 Salah cocok kini berarti absen milik siswa lain          Kalibrasi ambang (bawaan 40) sebelum B20 dinyalakan

 Gerbang atau internet mati membuat siswa tidak bisa      Pengaman job di 7.4, dan pengisian manual lewat halaman
 absen                                                    kehadiran

 Antrean pagi: ada jeda 3 detik setelah tiap scan,        Ukur jumlah siswa per menit. Kurangi jeda atau tambah gerbang
 ditambah waktu kirim gambar                              bila perlu

 Siswa terlambat karena antre                             Tentukan toleransi setelah mengukur antrean

 SSE lewat rewrite Vercel bisa terputus oleh batas        Uji di produksi. Tampilan harus bisa menyambung ulang
 waktu proxy

 WiFi sekolah memakai portal login atau WPA2-             Pastikan WPA2-Personal tanpa portal dan port 443 terbuka
 Enterprise

 Web Serial tidak tersedia di semua browser               Tetapkan komputer admin memakai Chrome atau Edge

 Skor turun karena sensor pendaftaran dan gerbang         Pakai tipe R503 yang sama dan uji antar sensor
 berbeda

 Layanan .NET hanya diamankan API key                     Jangan dibuka ke publik



12. Yang perlu dikonfirmasi
Planning ini memakai kolom "Usulan" bila tidak ada keputusan lain.

 #         Pertanyaan                                         Usulan yang dipakai

 1         Apakah jam masuk sama untuk semua kelas dan        Ya, satu jam masuk untuk sekolah
           hari?

 2         Kapan siswa yang belum scan menjadi Alpa?          Pukul 15.00, bisa diubah admin

 3         Apakah siswa scan saat pulang?                     Tidak

 4         Siapa yang mengisi izin, sakit, dan koreksi?       Admin dan wali kelas; admin yang menyetujui koreksi

 5         Dari mana menit terlambat dihitung?                Dari jam masuk, bukan dari akhir toleransi

 6         Apakah guru juga absen lewat fingerprint?          Belum di versi ini




Planning integrasi fingerprint, revisi 3 (opsi B)                                                          Halaman 13 dari 14
Lampiran A. Perubahan dari revisi 2
 Item                                                            Status           Alasan

 K3 opsi A                                                       Diganti          Scan sekarang mencatat absensi

 B1 kunci perangkat                                              Dinaikkan        Menjadi syarat pencatatan absensi

 E8 tanda hasil di gerbang                                       Dipecah          Tampilan hasil menjadi E9 dan wajib; ulang otomatis
                                                                                  tetap E8

 F1 client API                                                   Diperkecil       Sebagian besar sudah ada di repo

 F6 VITE_API_URL                                                 Dibatalkan       Repo memakai proxy origin yang sama

 F13, B8 riwayat scan                                            Dibatalkan       Digantikan halaman kehadiran (F16, B16)

 B12 ganti kunci                                                 Diperjelas       PUT /devices/:id terbukti tidak bisa mengganti kunci

 B13 sampai B20, F14 sampai F18, E9                              Baru             Untuk opsi B



Lampiran B. Istilah
 Istilah                                        Arti

 externalUserId                                 UUID user di database limen, satu-satunya identitas yang disimpan layanan fingerprint

 Capture                                        Gambar sidik jari mentah dari R503, tepat 18.432 byte

 Template                                       Hasil olah capture untuk mencocokkan, dibuat dan disimpan layanan .NET

 deviceKey                                      Kunci rahasia gerbang, muncul sekali saat perangkat dibuat, dikirim sebagai X-Device-
                                                Key

 Event                                          Satu kejadian scan dari siswa yang dikenali

 Catatan absensi                                Status resmi satu siswa pada satu tanggal

 Koreksi                                        Permintaan mengubah catatan resmi, berlaku setelah disetujui

 SSE                                            Koneksi satu arah dari server ke browser untuk hasil scan langsung

 Stasiun, gerbang                               Stasiun = ESP32 di meja admin. Gerbang = ESP32 di pintu




Planning integrasi fingerprint, revisi 3 (opsi B)                                                                             Halaman 14 dari 14
