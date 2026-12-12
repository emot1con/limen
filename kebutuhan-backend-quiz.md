# Kebutuhan Backend untuk Fitur Quiz LIMEN

Dokumen untuk: **Tim Backend LIMEN**
Dari: Tim Frontend LIMEN
Tanggal: 2026-12-12 · Versi 1

Dokumen ini merangkum semua catatan, pertanyaan, dan permintaan perubahan frontend untuk fitur quiz di semua role (siswa, guru mapel, guru wali, guru BK, admin). "Quiz" mencakup latihan soal, ulangan harian, PTS, PAS, dan remedial, karena semuanya memakai endpoint quiz yang sama dan dibedakan oleh `examType`.

## 1. Ringkasan

Ada satu masalah mendesak dan beberapa keputusan kontrak yang menunggu backend.

**Masalah mendesak (P0):** jawaban pilihan ganda yang benar dinilai **salah** oleh penilaian otomatis. Penyebabnya, ID opsi di lembar soal quiz (`1`, `2`) tidak sama dengan ID opsi di bank soal dan kunci jawaban (`A`, `B`). Akibatnya semua attempt yang dikerjakan lewat aplikasi berskor 0. Rinciannya ada di bagian 3.

**Yang paling kami butuhkan dari backend, berurutan:**

| No | Butir | Prioritas |
| --- | --- | --- |
| 1 | Samakan ID opsi antara bank soal, lembar soal, dan penilaian (Q-01) | P0 |
| 2 | Tetapkan format `userAnswer` untuk tiap tipe soal (Q-02) | P0 |
| 3 | Nilai ulang attempt yang sudah salah nilai (Q-03) | P0 |
| 4 | Aturan waktu dan jumlah percobaan: kapan boleh mulai, simpan, submit (S-01 sampai S-03) | P1 |
| 5 | Rilis nilai: siswa tidak boleh melihat nilai sebelum guru merilis (S-06, G-09) | P1 |
| 6 | Data attempt untuk guru: nama dan ID siswa, skor, umpan balik (G-01, G-02) | P1 |
| 7 | Endpoint yang belum ada: hapus quiz, ubah dan hapus bank soal (G-11, G-12) | P1 |
| 8 | Hak akses per kelas dan mapel yang diampu, termasuk guru wali dan guru BK (bagian 6 dan 8) | P1 |

**Arti label prioritas:**

- `P0`: hasil salah atau data bocor. Perlu segera.
- `P1`: fitur terblokir atau butuh keputusan kontrak sebelum bisa diselesaikan.
- `P2`: perbaikan atau kejelasan; tidak memblokir.

**Arti label sumber:**

- `Teramati`: dibaca langsung dari backend nyata (`api.limen.id`) pada 2026-12-12 dengan request GET, memakai akun uji siswa dan guru mapel.
- `Asumsi`: frontend berasumsi dan belum ada konfirmasi. Bila salah, fitur terkait gagal.
- `Belum ada`: endpoint atau field belum tersedia.

## 2. Peta fitur quiz per role

| Role | Yang dilakukan di aplikasi | Endpoint utama |
| --- | --- | --- |
| Siswa | Melihat daftar quiz kelasnya, mengerjakan (pilihan jawaban tersimpan otomatis), mengumpulkan. Siswa **tidak** melihat nilai quiz (keputusan B065, menunggu rilis nilai). | `GET /quizzes`, `GET /quizzes/:id`, `POST /quizzes/:id/attempts`, `PATCH /quiz-attempts/:id/answers/:key`, `POST /quiz-attempts/:id/submit`, `GET /quiz-attempts` |
| Guru mapel | Membuat bank soal dan soal, membuat quiz dari bank atau soal baru, mengatur jadwal, menautkan remedial, melihat rekap pengerjaan per kelas, menilai essay. | Semua endpoint bank soal dan quiz, `GET /quiz-attempts`, `PUT /quiz-attempts/:id/answers/:answerId/grade` |
| Guru wali | Frontend membuka halaman guru yang sama dengan guru mapel (`TeacherGuard`). Pembatasan sebenarnya harus di backend. | Sama dengan guru mapel |
| Guru BK | Sama dengan guru wali. | Sama dengan guru mapel |
| Admin | Sama dengan guru, tanpa batasan mapel. Boleh membuat quiz tanpa kelas. | Semua endpoint di atas |

Satu akun bisa memegang beberapa role (`user.roles`). Hak akses efektif harus berupa gabungan semua role.

**Alur singkat siswa:**

1. Buka daftar quiz kelas (`GET /quizzes?classId=`).
2. Buka detail untuk jadwal (`GET /quizzes/:id`).
3. Mulai (`POST /quizzes/:id/attempts`).
4. Muat lembar soal (`GET /quizzes/:id?attemptId=`).
5. Tiap pilihan jawaban langsung disimpan (`PATCH .../answers/:nomorSoal`).
6. Kumpulkan (`POST .../submit`).

**Alur singkat guru:**

1. Buat bank (`POST /question-banks`) lalu soal (`POST /question-banks/:id/questions`).
2. Buat quiz dengan `questionIds` dari bank (`POST /quizzes`).
3. Lihat pengerjaan per siswa (`GET /quiz-attempts?quizId=&studentUserId=`), lalu detailnya (`GET /quiz-attempts/:id`).
4. Nilai essay (`PUT .../grade`).

## 3. Masalah mendesak: penilaian otomatis salah

### Q-01 · ID opsi tidak konsisten antar endpoint

`P0` `Teramati`

- **Kondisi sekarang:** tiga tempat memakai bentuk ID opsi yang berbeda.

| Tempat | Bentuk ID opsi | Contoh dari data nyata |
| --- | --- | --- |
| Bank soal (`GET /question-banks/:bankId/questions`) | huruf | opsi `A` dan `B`, kunci `answerKey.correctOption: "A"` |
| Lembar soal quiz (`GET /quizzes/:quizId`) | angka | opsi `1` dan `2`; `questions[].id` juga angka |
| Penilaian otomatis saat submit | tampaknya huruf | jawaban `1` dinilai salah, jawaban `"B"` pada attempt seeder dinilai benar |

- **Contoh kasus (quiz "UH TEST 3"):** satu soal pilihan ganda "Pilih JAWABAN BENAR". Siswa memilih opsi "JAWABAN BENAR".

```json
// Bank soal: kunci berhuruf
{ "type": "pilihan_ganda",
  "options": [ {"id":"A","label":"JAWABAN BENAR"}, {"id":"B","label":"JAWABAN SALAH"} ],
  "answerKey": { "correctOption": "A" } }

// Lembar soal quiz yang diterima siswa: ID angka
"questions": [ { "id": 1, "questionNumber": 1, "type": "pilihan_ganda",
  "options": [ {"id":1,"label":"JAWABAN BENAR"}, {"id":2,"label":"JAWABAN SALAH"} ] } ]

// Hasil attempt: jawaban benar dinilai salah
{ "status": "graded", "score": 0,
  "answers": [ { "questionId": 1, "userAnswer": 1, "isCorrect": false } ] }
```

- **Penyebab:** frontend mengirim apa yang diterbitkan lembar soal, yaitu `userAnswer: 1`. Penilaian membandingkannya dengan kunci `"A"`, sehingga tidak cocok. Opsi `1` adalah "JAWABAN BENAR", sama dengan opsi `A` di bank.
- **Bukti lain:**
  - Attempt seeder (2026-11-28) berskor 100. Jawabannya berhuruf (`"B"`, `["A","B","D"]`, `true`, `8`) dan semuanya `isCorrect: true`, padahal lembar soalnya menampilkan opsi `1` sampai `5`.
  - Attempt "UH TEST 2" (pilihan ganda kompleks, jawaban `"1,3"`) dinilai `isCorrect: false`.
  - Empat attempt terbaru semuanya berskor 0. Jawabannya baru diperiksa pada dua di antaranya.
  - Contoh di collection sendiri tidak konsisten: lembar soal berisi opsi `1`, `2`, tetapi jawaban contoh `"B"`.
- **Diminta (pilih satu):**
  - [ ] **Opsi A (disarankan):** lembar soal menerbitkan ID opsi yang sama dengan bank soal (`A`, `B`, ...), dan `userAnswer` berisi ID opsi apa adanya. Tidak bergantung pada urutan opsi, sehingga aman bila opsi diacak.
  - [ ] **Opsi A2:** lembar soal tetap memakai ID angka, tetapi penilaian menerima ID angka itu dan memetakannya sendiri ke kunci.
  - [ ] **Opsi B (tidak disarankan):** jawaban harus berhuruf menurut urutan opsi (`1` menjadi `A`). Frontend lalu harus mengubah pengirimannya, dan pemetaan rusak bila urutan opsi berubah.
- **Dampak ke frontend:** pada Opsi A dan A2, frontend tidak perlu diubah untuk soal pilihan ganda. Pada Opsi B, frontend mengubah `toWireAnswer`.
- **Dampak bila dibiarkan:** nilai otomatis semua quiz pilihan ganda dari aplikasi salah. Guru melihat badge "Salah" pada jawaban yang benar di halaman penilaian. Siswa belum melihatnya karena nilai quiz disembunyikan, tetapi akan terasa begitu nilai dirilis.

### Q-02 · Format `userAnswer` per tipe soal

`P0` `Teramati` `Asumsi`

- **Kondisi sekarang:** backend menyimpan `userAnswer` apa adanya (angka, teks, array, atau boolean), jadi tidak ada penolakan. Frontend tidak tahu bentuk mana yang dinilai benar. Tabel ini merangkum yang dikirim frontend dan yang terbukti dinilai benar oleh backend.

| Tipe soal | Kunci di bank soal | Dikirim frontend sekarang | Terbukti dinilai benar (seeder) | Hasil dari UI |
| --- | --- | --- | --- | --- |
| `pilihan_ganda` | `correctOption: "A"` | angka `1` | `"B"` | salah |
| `pilihan_ganda_kompleks` | `correctOptions: ["A","C"]` | teks `"1,3"` | `["A","B","D"]` | salah |
| `benar_salah` | `correctOption: "benar"` (dari editor frontend) | teks `"benar"` atau `"salah"` | `true` | belum diuji |
| `essay` | `expectedAnswer`, `rubric` | teks bebas | teks bebas | dinilai manual guru |
| `rentang_nilai` (tipe lama) | rentang `min`/`max` | tidak bisa dikerjakan di UI | angka `8` | tidak berlaku |

- **Diminta:**
  - [ ] Tetapkan satu bentuk `userAnswer` per tipe soal, dan tulis di collection beserta contoh respons `isCorrect: true` untuk tiap tipe.
  - [ ] `pilihan_ganda_kompleks`: array ID opsi atau teks dipisah koma? Usulan kami: **array** (`["A","C"]`), sesuai yang sudah dinilai benar.
  - [ ] `benar_salah`: boolean atau `"benar"`/`"salah"`? Lembar soal tipe ini berisi `options: []`, jadi tidak ada ID opsi yang bisa dipakai. Mohon tetapkan salah satu. Kunci di bank sekarang `"benar"`/`"salah"` (teks), sedangkan jawaban seeder yang benar berupa boolean.
  - [ ] `rentang_nilai`: apakah tipe ini masih dipakai? Frontend hanya menampilkannya sebagai informasi dan tidak bisa mengerjakannya. Bila masih dipakai, jelaskan bentuk soal dan jawabannya.
  - [ ] Format yang salah sebaiknya ditolak dengan `422`, bukan disimpan lalu dinilai salah diam-diam.

### Q-03 · Nilai ulang attempt yang sudah salah nilai

`P0` `Teramati`

- **Kondisi sekarang:** siswa tidak bisa mengulang quiz dari aplikasi (satu kali kerja), sehingga attempt yang salah nilai akan tetap salah.
- **Diminta:**
  - [ ] Nilai ulang attempt yang sudah dinilai salah setelah Q-01 dan Q-02 diperbaiki. Minimal attempt uji pada Lampiran B.
  - [ ] Sediakan cara menilai ulang ke depan (endpoint admin, atau penilaian otomatis ulang saat kunci diperbaiki). Pilih yang paling mudah bagi backend.

### Q-04 · Contoh di collection

`P2` `Teramati`

- **Diminta:**
  - [ ] Contoh `GET /quiz-attempts/:attemptId` untuk tiap tipe soal, dengan `userAnswer` dan `isCorrect` yang konsisten dengan lembar soalnya.
  - [ ] Contoh `GET /quizzes/:quizId` untuk tiap tipe soal (sekarang hanya pilihan ganda).
  - [ ] Contoh respons error untuk aturan waktu dan percobaan (lihat bagian 4).
  - [ ] Dokumentasikan parameter `attemptId` pada `GET /quizzes/:quizId`, yang dipakai frontend tetapi belum ada di collection.

## 4. Siswa: mengerjakan quiz

### S-01 · Aturan memulai dan kode error

`P1` `Asumsi`

- **Kondisi sekarang:** frontend memanggil `POST /quizzes/:id/attempts` dan hanya menampilkan pesan umum bila gagal, karena belum ada kode error yang bisa dibedakan.
- **Diminta:**
  - [ ] Jelaskan apa yang terjadi bila siswa memulai **sebelum** `startTime`, **setelah** `endTime`, atau memulai **lagi** setelah attempt ada.
  - [ ] Bila tidak mau memakai kode HTTP yang berbeda, minimal beri `error.code` yang bisa dibedakan. Usulan:

| Situasi | HTTP | `error.code` (usulan) |
| --- | --- | --- |
| Mulai sebelum `startTime` | 409 | `QUIZ_NOT_STARTED` |
| Mulai atau simpan setelah `endTime` | 409 | `QUIZ_CLOSED` |
| Mulai bila sudah ada attempt | 409 | `ATTEMPT_ALREADY_EXISTS` (atau kembalikan attempt yang ada) |
| Simpan jawaban pada attempt yang sudah dikumpulkan | 409 | `ATTEMPT_ALREADY_SUBMITTED` |
| Mulai pada quiz tanpa jadwal (`startTime` `null`) | 409 | `QUIZ_NOT_SCHEDULED` |

### S-02 · Batas waktu pengerjaan

`P1` `Asumsi`

- **Kondisi sekarang:** saat `endTime` lewat, frontend hanya mengunci input; siswa tetap harus menekan "Kumpulkan". Frontend belum tahu apakah backend masih menerima simpan dan submit setelah `endTime`.
- **Diminta:**
  - [ ] Tetapkan perilaku saat `endTime` lewat: attempt dikumpulkan otomatis oleh backend, atau `PATCH`/`submit` ditolak, atau masih diterima dengan toleransi (berapa menit)?
  - [ ] Bila ada batas durasi per siswa (misalnya 60 menit sejak mulai), beri tahu field-nya. Frontend saat ini hanya memakai `startTime` dan `endTime` quiz.
  - [ ] Waktu dikirim dan diterima dalam UTC (ISO 8601 dengan `Z`). Mohon dikonfirmasi.

### S-03 · Jumlah percobaan dan remedial

`P1` `Asumsi`

- **Kondisi sekarang:** frontend menganggap satu quiz dikerjakan sekali per siswa dan tidak menyediakan pengulangan.
- **Diminta:**
  - [ ] Berapa kali satu siswa boleh membuat attempt pada satu quiz? Bila lebih dari satu, nilai mana yang dipakai (terbaru, tertinggi)?
  - [ ] Siapa yang boleh mengerjakan remedial (semua siswa kelas, atau hanya yang di bawah KKM)? Apakah ulangan harian boleh punya remedial? Saat ini frontend hanya mengizinkan penautan remedial dari PTS dan PAS.

### S-04 · Lembar soal dan kerahasiaan soal

`P1` `Asumsi` `Teramati`

- **Teramati:** lembar soal siswa tidak memuat kunci jawaban. Siswa mendapat `403` pada `GET /question-banks` dan `GET /question-banks/:bankId/questions`. Ini sudah sesuai harapan.
- **Kondisi sekarang:** frontend memanggil `GET /quizzes/:id` **sebelum** attempt dimulai, hanya untuk membaca jadwal. Respons memuat `questions` lengkap. Pada data uji kami, semua attempt sudah dimulai siswa uji, sehingga kami belum bisa memastikan apakah soal terlihat sebelum waktunya.
- **Diminta:**
  - [ ] Sebelum `startTime`, atau sebelum siswa memulai attempt, `GET /quizzes/:id` untuk siswa tidak memuat teks soal. Cukup metadata (judul, jadwal, `examType`) dan jumlah soal (`questionCount`).
  - [ ] Konfirmasi arti `?attemptId=` pada `GET /quizzes/:id`: lembar soal untuk attempt tertentu (mis. dengan urutan acak)?

### S-05 · Kepemilikan data siswa

`P1` `Asumsi`

- **Kondisi sekarang:** frontend memanggil `GET /quiz-attempts?studentUserId=<id sendiri>` dan `GET /quiz-attempts/:id`. Semua attempt yang ada di backend sekarang milik satu akun siswa uji, sehingga kami **belum bisa menguji** apakah siswa lain bisa membaca attempt orang lain.
- **Diminta:**
  - [ ] Pastikan siswa hanya bisa membaca attempt miliknya di `GET /quiz-attempts` (daftar tanpa filter hanya memuat miliknya) dan `GET /quiz-attempts/:id` (`403` atau `404` untuk milik orang lain). Mengganti ID tidak boleh membocorkan data.
  - [ ] Pastikan hanya pemilik attempt yang boleh `PATCH .../answers/...` dan `POST .../submit`.
  - [ ] Sediakan dua akun siswa uji di kelas yang sama agar kami bisa memverifikasi ini (lihat bagian 9).

### S-06 · Nilai dan hasil per soal dikirim ke siswa

`P1` `Teramati`

- **Kondisi sekarang:** respons ke siswa sudah memuat `score` dan `isCorrect` begitu attempt dikumpulkan (status langsung `graded`). Frontend menyembunyikan nilai ini di tampilan siswa (B065), tetapi datanya tetap terbaca lewat API.
- **Diminta:**
  - [ ] Jangan kirim `score` dan `isCorrect` ke siswa sebelum guru merilis nilai (lihat G-09). Sebelum rilis, kirim `null` atau hilangkan field.
  - [ ] Tentukan: setelah dirilis, apakah siswa boleh melihat jawaban yang benar?

### S-07 · Daftar quiz untuk siswa

`P1` `Teramati`

- **Teramati:** `GET /quizzes` tanpa filter untuk siswa mengembalikan 26 quiz: 7 milik kelas siswa uji dan 19 **tanpa kelas** (`classId: null`).
- **Diminta:**
  - [ ] Untuk siswa, `GET /quizzes` hanya mengembalikan quiz kelasnya sendiri (bukan hanya bila `?classId=` diisi). Quiz tanpa kelas tidak boleh tampil ke siswa.
  - [ ] Filter `classId` dan `subjectId` bersifat ketat: tidak meloloskan quiz ber-`classId` `null`. Frontend sekarang menyaring ulang di klien karena hal ini belum terverifikasi.
  - [ ] Hanya quiz yang sudah `publishedAt`/`startTime` terlihat oleh siswa? Mohon konfirmasi arti `publishedAt` (lihat G-08).

### S-08 · Frekuensi simpan jawaban dan rate limit

`P2` `Teramati`

- **Kondisi sekarang:** frontend memanggil `PATCH .../answers/:key` setiap kali siswa memilih jawaban (satu request per klik). Kami sempat terkena `429 RATE_LIMITED` pada endpoint login saat memeriksa data, dan belum tahu batas pada endpoint lain.
- **Diminta:**
  - [ ] Berapa batas request per menit per pengguna untuk endpoint simpan jawaban? Satu siswa dengan 40 soal bisa mengirim puluhan request dalam satu menit.
  - [ ] Bila batasnya ketat, sediakan simpan jawaban massal (satu request berisi banyak jawaban).

### S-09 · Kunci path simpan jawaban

`P1` `Asumsi`

- **Kondisi sekarang:** `PATCH /quiz-attempts/:attemptId/answers/:questionId` diisi frontend dengan **nomor soal** (`questionNumber`), sesuai deskripsi collection ("nomor soal"). Pada data nyata `questions[].id` dan `questionNumber` sama-sama berupa angka 1, 2, 3, sehingga tidak bisa dibedakan.
- **Diminta:**
  - [ ] Konfirmasi: path berisi `questionNumber` atau `questions[].id`? Bila keduanya berbeda pada suatu data, mana yang benar?
  - [ ] Konfirmasi `answers[].questionId` di respons attempt berisi nilai yang mana.
  - [ ] Frontend menganggap `GET /quiz-attempts/:id` memuat jawaban yang sudah tersimpan saat attempt masih `in_progress` (untuk melanjutkan pengerjaan), lengkap dengan `answerId`. Mohon dikonfirmasi.

## 5. Guru: membuat, mengelola, dan menilai quiz

### G-01 · Daftar attempt tidak memuat siswa

`P1` `Teramati`

- **Teramati:** item `GET /quiz-attempts` hanya berisi `attemptId`, `quizId`, `quizTitle`, `score`, `startedAt`, `status`, `submittedAt`. Tidak ada ID maupun nama siswa.
- **Dampak:** guru tidak bisa melihat siapa pemilik attempt dari satu panggilan. Halaman rekap penilaian memanggil `GET /quiz-attempts?quizId=&studentUserId=` **sekali per siswa** kelas (30 siswa = 30 request) dan mengandalkan filter `studentUserId` benar-benar diterapkan.
- **Diminta:**
  - [ ] Tambahkan `studentUserId` dan `studentName` pada item daftar, dan pastikan `GET /quiz-attempts?quizId=` untuk guru pengampu mengembalikan attempt **semua siswa** kelas. Dengan itu rekap cukup satu request.
  - [ ] Pastikan filter `studentUserId`, `status`, dan `quizId` diterapkan di server.
  - [ ] Tambahkan `classId` sebagai filter, agar guru bisa melihat attempt satu kelas.

### G-02 · Detail attempt kurang lengkap untuk guru

`P1` `Teramati`

- **Teramati:** tiap jawaban di `GET /quiz-attempts/:id` hanya berisi `answerId`, `questionId`, `userAnswer`, `isCorrect`.
- **Diminta:** tambahkan, agar nilai yang sudah diberikan bisa tampil lagi dan guru tidak perlu mencocokkan sendiri:
  - [ ] `type` (tipe soal) dan `questionNumber`.
  - [ ] `score` per jawaban (nilai yang diberikan untuk essay atau poin otomatis).
  - [ ] `feedback`, `gradedBy`, dan `gradedAt` (sudah dikirim saat `PUT .../grade`, tetapi tidak muncul lagi saat dibaca).
  - [ ] Untuk jawaban pilihan ganda, `correctAnswer` (hanya untuk guru) bila ingin ditampilkan.

### G-03 · Kunci dan rubrik essay untuk guru yang menilai

`P1` `Asumsi`

- **Kondisi sekarang:** saat menilai essay, frontend mencari kunci dan rubrik lewat bank soal mapel quiz, karena detail quiz tidak memuat kunci. Pencarian ini rapuh: ID soal di quiz berupa angka (`1`, `2`), sedangkan di bank berupa UUID.
- **Diminta:**
  - [ ] Untuk guru, detail attempt atau detail quiz memuat `answerKey` per soal (`expectedAnswer`, `rubric`, `correctOption(s)`). Untuk siswa tidak boleh dikirim.

### G-04 · ID soal di quiz tidak bisa dipetakan ke bank

`P1` `Teramati`

- **Teramati:** `GET /quizzes/:id` mengembalikan `questions[].id` berupa **angka** (1, 2, ...), sedangkan `PUT /quizzes/:id` meminta `questionIds` berupa **UUID** soal bank. Detail quiz tidak memuat UUID soal asal.
- **Dampak:** saat guru mengedit quiz, frontend mencocokkan soal dengan bank lewat isi teks pertanyaan dan opsi (`findQuestionUuidByContent`). Ini gagal bila dua soal bank berisi sama, atau soal bank sudah diubah.
- **Diminta:**
  - [ ] Tambahkan `bankQuestionId` (UUID soal bank) pada tiap `questions[]` di detail quiz untuk guru.
  - [ ] Bakukan ID soal dan opsi: satu bentuk saja di semua endpoint, atau jelaskan bahwa angka adalah nomor urut di dalam quiz.
  - [ ] Jelaskan apakah quiz **menyalin** soal dari bank (snapshot) atau **mereferensikannya**. Data yang teramati mengarah ke snapshot (ID di quiz berupa angka). Lihat G-13 untuk akibat mengubah soal bank.

### G-05 · Skor, skala nilai, dan status `graded`

`P1` `Asumsi`

- **Kondisi sekarang:** `PUT .../grade` menerima `{ isCorrect, score, feedback }`. Frontend hanya menolak skor negatif, karena rentang atasnya tidak diketahui. Contoh di collection memakai `score: 10.0`.
- **Diminta:**
  - [ ] Skala `score` per jawaban essay: berapa maksimumnya? Apakah ada poin per soal (frontend tidak mengirim poin saat membuat soal)?
  - [ ] Rumus nilai akhir attempt (`score`): 0 sampai 100? Bagaimana bobot soal pilihan ganda dan essay digabung? Apakah `score` dihitung ulang otomatis setelah guru menilai essay?
  - [ ] Kapan status menjadi `graded`: otomatis untuk quiz pilihan ganda murni, atau hanya setelah semua essay dinilai? Teramati saat ini: quiz pilihan ganda langsung `graded`. Pada attempt seeder, soal essay juga `isCorrect: true` tanpa penilaian guru; apakah essay otomatis dianggap benar?
  - [ ] Arti `essayPending` dan kapan nilainya berubah.
  - [ ] Dokumentasikan status yang mungkin: `in_progress`, `submitted`, `graded`. Status `graded` dan quiz tanpa jadwal belum ada di collection.

### G-06 · Koreksi ulang soal pilihan ganda

`P2` `Asumsi`

- **Kondisi sekarang:** guru hanya bisa menilai essay. Bila kunci jawaban salah atau soal dibatalkan, guru tidak bisa mengoreksi nilai pilihan ganda.
- **Diminta:**
  - [ ] Apakah `PUT .../grade` boleh dipakai untuk soal non-essay (override)? Bila tidak, usulkan cara lain: penilaian ulang otomatis setelah kunci diperbaiki.

### G-07 · Hak akses guru per kelas dan mapel

`P1` `Asumsi`

- **Kondisi sekarang:** frontend membatasi guru di tampilan: halaman penilaian hanya untuk pasangan kelas-mapel yang diampu (dari `teaching-assignments`). Itu hanya tampilan, bukan keamanan.
- **Diminta:**
  - [ ] `GET /quiz-attempts`, `GET /quiz-attempts/:id`, dan `PUT .../grade` hanya untuk guru yang mengampu kelas dan mapel quiz tersebut, serta admin. Guru lain mendapat `403`.
  - [ ] `PUT /quizzes/:id` dan `DELETE` hanya untuk pembuat quiz atau pengampu kelas-mapelnya, serta admin.
  - [ ] Bank soal dan soal hanya dikelola pemilik (`ownerId`) dan admin. Apakah guru lain pada mapel yang sama boleh **membaca** bank itu (untuk dipakai membuat quiz)?

### G-08 · Jadwal dan metadata quiz

`P1` `Teramati`

- **Kondisi sekarang:** frontend kini mewajibkan `startTime` dan `endTime` saat membuat quiz dan mengirim `publishedAt` sama dengan `startTime` (B067). Quiz lama bisa tanpa jadwal (`null`).
- **Teramati:** `GET /quizzes/:id` tidak memuat `subjectId`, `description`, dan `publishedAt`. `GET /quizzes` memuat `description` yang bisa berupa teks kosong.
- **Diminta:**
  - [ ] Validasi di server: `endTime` harus setelah `startTime`, dan keduanya wajib pada `POST`/`PUT`.
  - [ ] Arti `publishedAt`: apakah menentukan kapan quiz terlihat siswa, terpisah dari `startTime`? Frontend sekarang mengisinya sama dengan `startTime`.
  - [ ] Tambahkan `subjectId`, `description`, dan `publishedAt` pada `GET /quizzes/:id`.
  - [ ] Quiz lama tanpa `examType`: apakah backend mengisinya `latihan`? Bila tidak, quiz itu hilang dari daftar yang difilter.

### G-09 · Rilis nilai oleh guru

`P1` `Belum ada`

- **Kondisi sekarang:** setelah B065, siswa tidak pernah melihat nilai quiz di aplikasi, dan belum ada cara bagi guru untuk merilisnya (B066 menunggu backend).
- **Usulan:**
  - [ ] Field `scoreReleasedAt` (`null` selama belum dirilis) pada attempt atau quiz.
  - [ ] Endpoint bagi guru untuk merilis, misalnya `POST /quizzes/:id/release-scores` (per quiz) dan/atau `POST /quiz-attempts/:id/release` (per attempt).
  - [ ] Sebelum rilis, `score` dan `isCorrect` tidak dikirim ke siswa (lihat S-06).
- **Pertanyaan keputusan:** rilis per attempt, per siswa, atau per quiz? Otomatis setelah semua essay dinilai? Boleh ditarik kembali?

### G-10 · Quiz lama tanpa kelas dan `classId` pada `PUT`

`P1` `Teramati`

- **Teramati:** dari 26 quiz yang terlihat oleh akun siswa uji, 19 ber-`classId` `null`.
- **Kondisi sekarang:** `POST /quizzes` menerima `classId`. Untuk `PUT`, frontend **tidak mengirim** `classId` karena belum dikonfirmasi, sehingga quiz lama tidak bisa diberi kelas dari aplikasi.
- **Diminta:**
  - [ ] Apakah `PUT /quizzes/:id` menerima `classId`? Bila ya, frontend akan mengirimnya.
  - [ ] Migrasi quiz lama: isi `classId` bila bisa ditentukan, atau tandai sebagai arsip. Halaman koreksi lama untuk quiz tanpa kelas akan dihapus (B063) setelah semua quiz terikat kelas.
  - [ ] Apakah `PUT` quiz wajib payload lengkap? Frontend selalu mengirim lengkap. Apakah `PUT` tanpa `remedialQuizId` **menghapus** tautan remedial?

### G-11 · Hapus quiz

`P1` `Belum ada`

- **Diminta:**
  - [ ] `DELETE /quizzes/:quizId` (frontend belum punya tombol hapus latihan, ujian, dan remedial).
  - [ ] Aturan: apakah quiz yang sudah punya attempt boleh dihapus? Usulan: tidak boleh (`409`), atau pakai arsip (soft delete) agar nilai siswa tetap ada.

### G-12 · Bank soal: ubah dan hapus

`P1` `Belum ada`

- **Diminta:**
  - [ ] `PUT /question-banks/:bankId` (ubah nama) dan `DELETE /question-banks/:bankId`.
  - [ ] `GET /question-banks/:bankId` (detail satu bank). Frontend sekarang mencari bank lewat daftar berhalaman karena endpoint ini tidak ada.
  - [ ] Field `name` pada bank soal sudah dikirim backend dan **wajib** pada `POST` (frontend mengisi dari label mapel dan scope), tetapi belum ada di collection. Mohon dicatat.
  - [ ] Apakah ada batasan unik `(owner, subjectId, scope)`? Apakah server membatasi daftar bank ke pemiliknya?

### G-13 · Mengubah atau menghapus soal yang sudah dipakai quiz

`P1` `Asumsi`

- **Kondisi sekarang:** halaman bank soal menampilkan peringatan bahwa perubahan soal "dapat memengaruhi kuis atau latihan yang memakai soal ini". Frontend tidak tahu apakah itu benar.
- **Diminta:**
  - [ ] Apa akibat `PUT` atau `DELETE /questions/:id` pada soal yang sudah dipakai quiz? Apakah quiz memakai salinan (snapshot) sehingga tidak berubah?
  - [ ] Apakah `DELETE` soal ditolak bila soal dipakai quiz yang sudah punya attempt?
  - [ ] Apakah mengubah soal pada quiz yang sudah ada attempt-nya (`PUT /quizzes/:id` dengan `questionIds` baru) diizinkan? Usulan: tolak, atau minta konfirmasi, karena jawaban lama bisa tidak cocok lagi.

### G-14 · Pengaitan quiz ke mapel dan kelas

`P2` `Asumsi`

- **Kondisi sekarang:** guru memilih pasangan "Kelas - Mapel" dari penugasan mengajarnya; frontend mengirim `subjectId` dan `classId`.
- **Diminta:**
  - [ ] Validasi di server bahwa guru memang mengampu `classId` + `subjectId` itu (kecuali admin).
  - [ ] Validasi `remedialQuizId`: harus quiz mapel yang sama, dan hanya untuk `examType` `pts` atau `pas`.
  - [ ] Validasi `questionIds`: minimal satu soal, semua soal ada, dan bank soal asal bermapel sama dengan quiz.

## 6. Guru wali dan guru BK

`P1` `Asumsi`

- **Kondisi sekarang:** frontend memakai guard guru yang sama untuk guru mapel, guru wali, dan guru BK, sehingga ketiganya bisa membuka halaman quiz, bank soal, dan penilaian. Itu sekadar akibat guard, bukan keputusan produk.
- **Diminta keputusan:**
  - [ ] Apakah guru wali dan guru BK boleh membuat bank soal dan quiz? Frontend mensyaratkan pasangan kelas-mapel dari penugasan mengajar, yang biasanya tidak dimiliki guru BK.
  - [ ] Apakah guru wali boleh **melihat** pengerjaan dan nilai quiz siswa kelas walinya (hanya baca)? Apakah boleh menilai?
  - [ ] Apakah guru BK boleh melihat pengerjaan quiz siswa yang dibimbingnya?
  - [ ] Bila ya, jelaskan batas datanya (kelas wali, siswa bimbingan), dan kami sesuaikan menu di frontend.

## 7. Admin

`P2` `Asumsi`

- **Kondisi sekarang:** admin memakai halaman guru. Admin boleh membuat bank untuk mapel mana pun dan membuat quiz **tanpa kelas** (kunci `classId` tidak dikirim).
- **Diminta:**
  - [ ] Konfirmasi bahwa admin boleh membuat quiz tanpa `classId`. Bila nanti `classId` diwajibkan semua role, kami sesuaikan.
  - [ ] Konfirmasi admin boleh melihat semua attempt, menilai essay, dan merilis nilai.
  - [ ] Akun uji admin dipakai untuk memeriksa data; mohon admin tidak dibatasi oleh aturan pengampu kelas.

## 8. Matriks hak akses quiz

Sebagian besar baris adalah harapan frontend (`Asumsi`). Baris bertanda **teramati** sudah diverifikasi dengan akun uji.

Keterangan: `Ya` boleh, `Tidak` harus `403`, `Sendiri` hanya data milik sendiri, `Diampu` hanya kelas dan mapel yang diampu, `?` perlu keputusan (bagian 6).

| Endpoint | Siswa | Guru mapel | Guru wali | Guru BK | Admin | Catatan |
| --- | --- | --- | --- | --- | --- | --- |
| `GET /question-banks` | Tidak | Ya | ? | ? | Ya | Siswa 403 **teramati** |
| `POST /question-banks` | Tidak | Ya | ? | ? | Ya | |
| `PUT`, `DELETE /question-banks/:id` | Tidak | Ya | ? | ? | Ya | **Belum ada** |
| `GET /question-banks/:id/questions` | Tidak | Ya | ? | ? | Ya | Memuat `answerKey`. Siswa 403 **teramati** |
| `POST /question-banks/:id/questions` | Tidak | Ya | ? | ? | Ya | |
| `PUT`, `DELETE /questions/:id` | Tidak | Ya | ? | ? | Ya | |
| `GET /quizzes` | Sendiri (kelasnya) | Ya | ? | ? | Ya | Siswa melihat quiz tanpa kelas (S-07) |
| `GET /quizzes/:id` | Ya | Ya | ? | ? | Ya | Tanpa `answerKey` **teramati**. Soal sebelum mulai (S-04) |
| `POST /quizzes` | Tidak | Diampu | ? | ? | Ya | |
| `PUT /quizzes/:id` | Tidak | Diampu | ? | ? | Ya | |
| `DELETE /quizzes/:id` | Tidak | Diampu | ? | ? | Ya | **Belum ada** |
| `POST /quizzes/:id/attempts` | Ya | Tidak | Tidak | Tidak | Tidak | |
| `GET /quiz-attempts` | Sendiri | Diampu | ? | ? | Ya | |
| `GET /quiz-attempts/:id` | Sendiri | Diampu | ? | ? | Ya | |
| `PATCH /quiz-attempts/:id/answers/:key` | Sendiri | Tidak | Tidak | Tidak | Tidak | |
| `POST /quiz-attempts/:id/submit` | Sendiri | Tidak | Tidak | Tidak | Tidak | |
| `PUT /quiz-attempts/:id/answers/:answerId/grade` | Tidak | Diampu | ? | ? | Ya | |
| Rilis nilai (usulan, G-09) | Tidak | Diampu | ? | ? | Ya | **Belum ada** |

Hal umum yang sudah sesuai harapan (**teramati**): `GET /students` ditolak untuk siswa (403), semua respons memakai envelope `{ data, meta }` dengan `meta.requestId`, dan daftar berhalaman memuat `page`, `pageSize`, `total`, `totalPages`.

## 9. Data lama dan data uji

### D-01 · Data lama yang perlu dimigrasi

`P2` `Teramati`

Pemeriksaan 2026-12-12: dari 22 soal bank, 4 memakai bentuk lama.

- [ ] `options` bernilai `null` atau `{ choices: [{ id, text }] }`, dan `answerKey.correct` berupa array atau boolean. Mohon dimigrasi ke `options: [{ id, label }]` dan `correctOption` / `correctOptions`.
- [ ] Tipe `rentang_nilai` (lihat Q-02).
- [ ] 19 dari 26 quiz (dilihat dari akun siswa uji) tanpa `classId` (G-10), dan ada quiz tanpa jadwal (`startTime` dan `endTime` `null`).
- [ ] Frontend masih menoleransi bentuk lama, tetapi kami berencana menghapus toleransi itu setelah data dimigrasi.

### D-02 · Data uji yang kami butuhkan

`P1`

- [ ] Dua akun siswa di kelas yang sama (untuk menguji isolasi data, S-05), ditambah satu siswa di kelas lain.
- [ ] Akun guru mapel pengampu kelas itu, dan satu guru mapel yang **tidak** mengampunya (untuk menguji G-07).
- [ ] Akun guru wali dan guru BK dengan data kelas wali dan siswa bimbingan.
- [ ] Quiz untuk tiap tipe soal (pilihan ganda, pilihan ganda kompleks, benar/salah, essay) dengan kunci yang jelas.
- [ ] Quiz yang belum mulai, sedang berlangsung, dan sudah lewat `endTime`.
- [ ] Attempt berisi essay yang belum dinilai, dan attempt yang sudah `graded`.

### D-03 · Rate limit

`P2` `Teramati`

- [ ] Berapa batas request per menit (`429 RATE_LIMITED`)? Login sempat terblokir setelah beberapa kali percobaan berturut-turut dari satu mesin. Halaman rekap guru mengirim banyak request sekaligus (G-01), dan siswa mengirim satu request per jawaban (S-08).

## 10. Daftar periksa ringkas untuk backend

**P0, kerjakan lebih dulu**

- [ ] Q-01 Samakan ID opsi (bank, lembar soal, penilaian).
- [ ] Q-02 Tetapkan format `userAnswer` per tipe soal, dan tolak format yang salah.
- [ ] Q-03 Nilai ulang attempt yang salah nilai (Lampiran B).

**P1, butuh keputusan atau endpoint**

- [ ] S-01 Aturan mulai dan kode error. S-02 Batas waktu. S-03 Jumlah percobaan dan remedial.
- [ ] S-04 Sembunyikan soal sebelum waktunya. S-05 Isolasi data siswa. S-06 Jangan kirim nilai ke siswa sebelum rilis.
- [ ] S-07 Daftar quiz siswa hanya kelasnya. S-09 Konfirmasi kunci path simpan jawaban.
- [ ] G-01 Siswa pada daftar attempt. G-02 Detail attempt lengkap. G-03 Kunci essay untuk guru. G-04 `bankQuestionId` pada soal quiz.
- [ ] G-05 Skala skor, rumus nilai akhir, dan status `graded`. G-07 Hak akses per kelas dan mapel. G-08 Jadwal dan `publishedAt`.
- [ ] G-09 Rilis nilai. G-10 `classId` pada `PUT` dan migrasi quiz lama. G-11 Hapus quiz. G-12 Ubah dan hapus bank soal. G-13 Akibat mengubah soal yang dipakai quiz.
- [ ] Bagian 6 Keputusan guru wali dan guru BK. D-02 Data uji.

**P2, perbaikan dan kejelasan**

- [ ] Q-04 Contoh di collection. S-08 Batas simpan jawaban. G-06 Koreksi ulang pilihan ganda. G-14 Validasi pengaitan. Bagian 7 Admin. D-01 Migrasi data lama. D-03 Rate limit.

## Lampiran A. Usulan bentuk kontrak (Opsi A)

Bentuk ini hanya usulan agar semua permintaan di atas mudah dibayangkan. Backend bebas memilih bentuk lain, selama konsisten dan terdokumentasi.

**Lembar soal untuk siswa** (`GET /quizzes/:id?attemptId=...`): ID opsi sama dengan bank, tanpa kunci.

```json
{ "id": "…", "title": "UH TEST 3", "classId": "…", "examType": "ulangan_harian",
  "startTime": "2026-12-12T02:00:00Z", "endTime": "2026-12-12T03:00:00Z",
  "questionCount": 3,
  "questions": [
    { "id": 1, "questionNumber": 1, "type": "pilihan_ganda", "question": "…",
      "options": [ {"id":"A","label":"…"}, {"id":"B","label":"…"} ] },
    { "id": 2, "questionNumber": 2, "type": "pilihan_ganda_kompleks", "question": "…",
      "options": [ {"id":"A","label":"…"}, {"id":"B","label":"…"}, {"id":"C","label":"…"} ] },
    { "id": 3, "questionNumber": 3, "type": "benar_salah", "question": "…",
      "options": [ {"id":"benar","label":"Benar"}, {"id":"salah","label":"Salah"} ] }
  ] }
```

**Menyimpan jawaban** (`PATCH /quiz-attempts/:id/answers/:key`):

```json
{ "userAnswer": "A" }
{ "userAnswer": ["A", "C"] }
{ "userAnswer": "benar" }
{ "userAnswer": "Teks jawaban essay." }
```

**Detail attempt untuk guru** (`GET /quiz-attempts/:id`): jawaban lengkap dengan skor dan kunci.

```json
{ "attemptId": "…", "quizId": "…", "studentUserId": "…", "studentName": "…",
  "status": "graded", "score": 85.0, "essayPending": false, "scoreReleasedAt": null,
  "answers": [
    { "answerId": "…", "questionId": 1, "questionNumber": 1, "type": "pilihan_ganda",
      "userAnswer": "A", "isCorrect": true, "score": 10.0,
      "answerKey": { "correctOption": "A" } },
    { "answerId": "…", "questionId": 4, "questionNumber": 4, "type": "essay",
      "userAnswer": "…", "isCorrect": true, "score": 8.0, "feedback": "…",
      "gradedBy": "…", "gradedAt": "2026-12-12T04:00:00Z",
      "answerKey": { "expectedAnswer": "…", "rubric": "…" } }
  ] }
```

**Detail attempt untuk siswa:** sebelum rilis nilai, `score`, `isCorrect`, dan `answerKey` tidak dikirim.

## Lampiran B. Data referensi dari backend nyata

Semua ID di bawah adalah data uji. Dibaca pada 2026-12-12.

| Keterangan | Quiz | Attempt | Hasil |
| --- | --- | --- | --- |
| "UH TEST 3": 1 soal pilihan ganda, jawaban `1` | `4c320cbc-8d33-4a6b-84cf-986e3cac69c4` | `94084278-d1b3-4634-bac4-1ed2eeb10f12` | `isCorrect: false`, skor 0 |
| "UH TEST 2": pilihan ganda kompleks, jawaban `"1,3"` | `87580525-ca68-465c-a1ad-8fbfecbf921d` | `08cc8190-a80a-4a4b-9a36-ca9aaf631b11` | `isCorrect: false`, skor 0 |
| "UH Kelas testing informatika" (jawaban belum diperiksa) | `df05675f-d968-49ae-a9b7-9d2d82f2a998` | `bd9279e4-3aad-40d7-8de4-416b3f936eb2` | skor 0 |
| "TEST POSTMAN 2" (jawaban belum diperiksa) | `0dfb8b8f-5044-40e0-8d1b-2284a3dbf42f` | `dfed940f-2a17-4421-bc3a-3a5c2b417176` | skor 0 |
| "Quiz Testing Seeder": 5 soal, jawaban berhuruf | `0186b1a0-d7bd-47a3-a5d4-0757ebd195dd` | `8a6dd950-1fcd-42eb-8d5f-7f4f6000e5b6` | semua `isCorrect: true`, skor 100 |

Bank soal untuk "UH TEST 3": bank `49d5a0a7-7f78-4154-9f8a-ed468bb51ca6` ("Bank Ujian · Informatika Kelas 10", scope `ujian`, 4 soal). Soal yang dipakai: `97dcbffd-b96b-4a2b-bb9c-ed5557c91d9b`, kunci `A`. Kelas: `acacd43c-aa47-4745-8c87-7615d4147ac7`. Mapel: `d8a417cb-a56a-469a-bc69-742333943b16`.

Cara mereproduksi Q-01:

1. Login sebagai siswa uji, lalu `GET /api/v1/quiz-attempts/94084278-d1b3-4634-bac4-1ed2eeb10f12`. Perhatikan `userAnswer: 1` dan `isCorrect: false`.
2. Login sebagai guru mapel, lalu `GET /api/v1/question-banks/49d5a0a7-7f78-4154-9f8a-ed468bb51ca6/questions`. Perhatikan kunci `A` pada soal "Pilih JAWABAN BENAR".
3. Bandingkan dengan `GET /api/v1/quizzes/4c320cbc-8d33-4a6b-84cf-986e3cac69c4`, yang memakai ID opsi `1` dan `2`.

## Lampiran C. Istilah

| Istilah | Arti |
| --- | --- |
| `examType` | Jenis quiz: `latihan`, `ulangan_harian`, `pts`, `pas`, `remedial`. |
| Attempt | Satu kali pengerjaan quiz oleh satu siswa. |
| Status attempt | `in_progress` (berjalan), `submitted` (dikumpulkan), `graded` (sudah dinilai). |
| Bank soal | Kumpulan soal milik guru per mapel, dengan `scope` `latihan` atau `ujian`. |
| `answerKey` | Kunci jawaban soal (`correctOption`, `correctOptions`, `expectedAnswer`, `rubric`). Hanya untuk guru dan admin. |
| Pasangan kelas-mapel | Satu penugasan mengajar: guru X mengajar mapel Y di kelas Z. |
| B0xx | Nomor item backlog frontend, hanya sebagai rujukan. |

Dokumen terkait di repo frontend: `docs/kebutuhan-backend.md` (catatan umum semua fitur), `docs/rules/hak-akses-api.md` (matriks hak akses seluruh API), `docs/api/limen_api_collection.json` (collection).
