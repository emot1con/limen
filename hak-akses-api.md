# Hak Akses Role ke API

Matriks role terhadap endpoint (path dan method) untuk backend REST LIMEN. Prefix semua path: `/api/v1`.

## Status dokumen (baca dulu)

`docs/api/limen_api_collection.json` **tidak mencatat role per endpoint**. Collection hanya memuat deskripsi, contoh request, dan contoh respons; satu-satunya contoh error otorisasi yang ada adalah `401` pada `/auth/login` dan `/auth/me`, tidak ada contoh `403`. Karena itu matriks ini disusun dari tiga sumber, dan **belum diverifikasi ke backend nyata**:

| Kode | Sumber |
| --- | --- |
| **C** | Kalimat deskripsi di collection, misalnya "Admin membuat pengguna baru", "Siswa memulai pengerjaan kuis", "Guru BK / Wali kelas membuat catatan konseling" |
| **F** | Pemakaian di frontend: guard route (`src/routes/guards/`), `ROLE_FEATURE_MAP` (`src/pages/dashboard/constants.ts`), dan file `api.ts` tiap fitur |
| **B** | Harapan yang sudah ditulis di [`notes/BACKEND.md`](../notes/BACKEND.md) bagian 1 |

Bila matriks ini berbeda dengan perilaku backend, backend yang benar. Perbarui dokumen ini dan jangan menebak (lihat prioritas di [`README.md`](./README.md)).

Frontend **bukan** kontrol akses. Guard route hanya mengatur navigasi; otorisasi sebenarnya ada di backend.

## Legenda

| Simbol | Arti |
| --- | --- |
| ✅ | Diizinkan dan dipakai/diharapkan oleh frontend |
| 🔒 | Diizinkan hanya untuk data milik sendiri (ID di path/query harus milik akun yang login) |
| ❌ | Harus ditolak (`403`) |
| ❔ | Tidak ada dasar di C/F/B; belum diputuskan. Jangan diandalkan sebelum backend mengonfirmasi |

Singkatan kolom: **Sis** = `siswa`, **GM** = `guru_mapel`, **GW** = `guru_wali`, **BK** = `guru_bk`, **Adm** = `admin`.

## Aturan umum

- Role ada di `user.roles` (array). Satu akun bisa memegang beberapa role; hak akses efektif adalah **gabungan** semua role.
- Semua endpoint selain `POST /auth/login` memerlukan cookie `session`. Request mutasi (`POST`, `PUT`, `PATCH`, `DELETE`) juga memerlukan header `X-CSRF-Token` (nilai cookie `csrf`).
- Tanpa sesi: `401 UNAUTHENTICATED`. Sesi valid tetapi role tidak berhak: `403`.
- `:studentId` sama dengan `userId` siswa (B).
- Guru wali dan guru BK memakai guard route guru (`TeacherGuard`) yang sama dengan guru mapel, sehingga di frontend halaman guru (absensi, tugas, ujian, penilaian) terbuka untuk ketiganya. Kolom GM/GW/BK pada endpoint akademik diisi sama karena itu. Pembatasan nyata (misalnya hanya kelas yang diajar atau diwalikan) harus dilakukan backend.
- `admin` memakai route guru dan route admin. `VITE_ADMIN_ROLE_MODE` hanya mengubah tampilan dashboard dan bukan hak akses; di sisi API admin tetap `admin`.
- Mengganti ID di path/query tidak boleh membocorkan data orang lain pada endpoint bertanda 🔒 (B).

## 1. Autentikasi dan profil

| Method | Path | Sis | GM | GW | BK | Adm | Catatan |
| --- | --- | --- | --- | --- | --- | --- | --- |
| POST | `/auth/login` | publik | publik | publik | publik | publik | Menyetel cookie `session` dan `csrf`. Satu-satunya mutasi tanpa CSRF |
| GET | `/auth/me` | ✅ | ✅ | ✅ | ✅ | ✅ | Identitas dan `roles` akun login |
| POST | `/auth/logout` | ✅ | ✅ | ✅ | ✅ | ✅ | Menghapus sesi dan cookie |
| POST | `/users/:userId/password-reset` | ❌ | ❌ | ❌ | ❌ | ✅ | C: "Admin mereset password". Belum dipakai frontend |

## 2. Administrasi sekolah

| Method | Path | Sis | GM | GW | BK | Adm | Catatan |
| --- | --- | --- | --- | --- | --- | --- | --- |
| GET | `/settings/school` | ❌ | ❌ | ❌ | ❌ | ✅ | Belum dipakai frontend |
| PUT | `/settings/school` | ❌ | ❌ | ❌ | ❌ | ✅ | Jam masuk dan toleransi terlambat |
| GET | `/devices` | ❌ | ❌ | ❌ | ❌ | ✅ | Belum dipakai frontend |
| POST | `/devices` | ❌ | ❌ | ❌ | ❌ | ✅ | Mengembalikan `deviceKey` |
| PUT | `/devices/:deviceId` | ❌ | ❌ | ❌ | ❌ | ✅ | |
| GET | `/users` | ❌ | 🔒 | 🔒 | 🔒 | ✅ | F: dipakai halaman Akun Siswa dan Akun Guru (admin); Dipakai guru untuk melihat siswa sesuai kebutuhannya (terbatas pada kelas/mata pelajaran yang ia pegang. Atau siswa di kelas yang ia pegang sebagai wali kelas) |
| POST | `/users` | ❌ | ❌ | ❌ | ❌ | ✅ | C: "Admin membuat pengguna baru". Nomor telepon wajib untuk siswa dan guru |
| GET | `/users/:userId` | ❌ | 🔒 | 🔒 | 🔒 | ✅ | |
| PUT | `/users/:userId` | ❌ | ❌ | ❌ | ❌ | ✅ | Nama, status, roles. Perubahan `roles` hanya admin |

## 3. Akademik

| Method | Path | Sis | GM | GW | BK | Adm | Catatan |
| --- | --- | --- | --- | --- | --- | --- | --- |
| GET | `/classes` | ✅ | ✅ | ✅ | ✅ | ✅ | B: siswa boleh membaca |
| POST | `/classes` | ❌ | ❌ | ❌ | ❌ | ✅ | |
| PUT | `/classes/:classId` | ❌ | ❌ | ❌ | ❌ | ✅ | Termasuk menetapkan wali kelas |
| GET | `/subjects` | ✅ | ✅ | ✅ | ✅ | ✅ | B: siswa boleh membaca |
| POST | `/subjects` | ❌ | ❌ | ❌ | ❌ | ✅ | |
| GET | `/students` | ❌ | ✅ | ✅ | ✅ | ✅ | F: dipakai tugas, koreksi, absensi. Daftar semua siswa tidak untuk siswa |
| GET | `/students/:studentId` | 🔒 | ✅ | ✅ | ✅ | ✅ | B: siswa hanya miliknya |
| PATCH | `/students/:studentId` | ❌ | ❌ | ❌ | ❌ | ✅ | NIS dan pindah kelas |
| GET | `/teaching-assignments` | ✅ | ✅ | ✅ | ✅ | ✅ | B: siswa memakai `?classId=` |
| POST | `/teaching-assignments` | ❌ | ❌ | ❌ | ❌ | ✅ | Satu guru boleh lebih dari satu penugasan |
| GET | `/schedules` | ✅ | ✅ | ✅ | ✅ | ✅ | B: siswa memakai `?classId=`. Belum ada filter `teacherUserId`, frontend menyaring sendiri |
| POST | `/schedules` | ❌ | ❌ | ❌ | ❌ | ✅ | `kind`: `pelajaran`, `ujian`, `tryout` |
| PUT | `/schedules/:scheduleId` | ❌ | ❌ | ❌ | ❌ | ✅ | |
| DELETE | `/schedules/:scheduleId` | ❌ | ❌ | ❌ | ❌ | ✅ | |

## 4. Penilaian, tugas, dan laporan

| Method | Path | Sis | GM | GW | BK | Adm | Catatan |
| --- | --- | --- | --- | --- | --- | --- | --- |
| GET | `/assessments` | ❌ | ✅ | ✅ | ✅ | ✅ | B: siswa ditolak pada "nilai" |
| POST | `/assessments` | ❌ | ✅ | ✅ | ✅ | ✅ | Jenis penilaian dan KKM |
| GET | `/assessments/:assessmentId/scores` | ❌ | ✅ | ✅ | ✅ | ✅ | |
| PUT | `/assessments/:assessmentId/scores/:studentUserId` | ❌ | ✅ | ✅ | ✅ | ✅ | Input/revisi nilai |
| GET | `/assignments` | ✅ | ✅ | ✅ | ✅ | ✅ | B: siswa memakai `?classId=&subjectId=` |
| POST | `/assignments` | ❌ | ✅ | ✅ | ✅ | ✅ | C: "Guru membuat tugas" |
| PUT | `/assignments/:assignmentId` | ❌ | ✅ | ✅ | ✅ | ✅ | Idealnya hanya pembuat tugas |
| GET | `/assignments/:assignmentId/submissions` | ❌ | ✅ | ✅ | ✅ | ✅ | |
| PUT | `/assignments/:assignmentId/submissions/:studentUserId` | ❌ | ✅ | ✅ | ✅ | ✅ | Guru menilai pengumpulan |
| GET | `/reports/attendance` | 🔒 | ✅ | ✅ | ✅ | ✅ | B: siswa dengan `?studentUserId=` miliknya |
| GET | `/reports/grades` | ❌ | ✅ | ✅ | ✅ | ✅ | Rekap kelas dan mapel |
| GET | `/students/:studentId/report-card` | ✅ | ✅ | ✅ | ✅ | ✅ | F: dipakai halaman Penilaian guru. Akses siswa ke rapor sendiri belum diputuskan |

Belum ada di collection (B): siswa mengumpulkan tugas dan membaca status pengumpulannya sendiri.

## 5. Bank soal, kuis, dan ujian

Latihan soal dan ujian memakai endpoint quiz yang sama, dibedakan oleh `examType`.

| Method | Path | Sis | GM | GW | BK | Adm | Catatan |
| --- | --- | --- | --- | --- | --- | --- | --- |
| GET | `/question-banks` | ❌ | ✅ | ✅ | ✅ | ✅ | Bank soal milik guru |
| POST | `/question-banks` | ❌ | ✅ | ✅ | ✅ | ✅ | `scope`: `latihan` atau `ujian` |
| GET | `/question-banks/:bankId/questions` | ❌ | ✅ | ✅ | ✅ | ✅ | Memuat `answerKey`, **wajib** ditolak untuk siswa (B) |
| POST | `/question-banks/:bankId/questions` | ❌ | ✅ | ✅ | ✅ | ✅ | |
| PUT | `/questions/:questionId` | ❌ | ✅ | ✅ | ✅ | ✅ | |
| DELETE | `/questions/:questionId` | ❌ | ✅ | ✅ | ✅ | ✅ | |
| GET | `/quizzes` | ✅ | ✅ | ✅ | ✅ | ✅ | B: siswa memakai `?classId=` |
| POST | `/quizzes` | ❌ | ✅ | ✅ | ✅ | ✅ | C: "Guru merakit kuis" |
| PUT | `/quizzes/:quizId` | ❌ | ✅ | ✅ | ✅ | ✅ | |
| GET | `/quizzes/:quizId` | ✅ | ✅ | ✅ | ✅ | ✅ | Dipanggil siswa sebelum attempt. Soal sebaiknya disembunyikan sebelum mulai (B) |
| POST | `/quizzes/:quizId/attempts` | ✅ | ❌ | ❌ | ❌ | ❌ | C: "Siswa memulai pengerjaan". Role lain tidak punya alasan memanggil |
| GET | `/quiz-attempts` | 🔒 | ✅ | ✅ | ✅ | ✅ | Siswa memakai `?studentUserId=` miliknya (B) |
| GET | `/quiz-attempts/:attemptId` | 🔒 | ✅ | ✅ | ✅ | ✅ | Siswa hanya attempt miliknya (B) |
| PATCH | `/quiz-attempts/:attemptId/answers/:questionId` | 🔒 | ❌ | ❌ | ❌ | ❌ | Simpan jawaban sementara, hanya pemilik attempt |
| POST | `/quiz-attempts/:attemptId/submit` | 🔒 | ❌ | ❌ | ❌ | ❌ | Hanya pemilik attempt |
| PUT | `/quiz-attempts/:attemptId/answers/:answerId/grade` | ❌ | ✅ | ✅ | ✅ | ✅ | C: "Guru menilai jawaban essay" |

Belum ada di collection (B): `DELETE /quizzes/:quizId`, `PUT`/`DELETE /question-banks/:bankId`.

## 6. Minat bakat, passing grade, dan konseling

Belum dipakai frontend (menu Wali Kelas dan BK masih placeholder).

| Method | Path | Sis | GM | GW | BK | Adm | Catatan |
| --- | --- | --- | --- | --- | --- | --- | --- |
| GET | `/students/:studentId/aptitude-results` | 🔒 | ❌ | ✅ | ✅ | ✅ | |
| POST | `/students/:studentId/target-majors` | 🔒 | ❌ | ❌ | ❌ | ✅ | C: "Siswa menetapkan program studi/universitas target" |
| GET | `/passing-grades` | ✅ | ✅ | ✅ | ✅ | ✅ | Data referensi |
| GET | `/passing-grades/:passingGradeId` | ✅ | ✅ | ✅ | ✅ | ✅ | |
| GET | `/counseling-notes` | ❌ | ❌ | ✅ | ✅ | ✅ | Data sensitif. Akses siswa ke catatan sendiri belum diputuskan |
| POST | `/counseling-notes` | ❌ | ❌ | ✅ | ✅ | ❌ | C: "Guru BK / Wali kelas" |
| PUT | `/counseling-notes/:noteId` | ❌ | ❌ | ✅ | ✅ | ❌ | Idealnya hanya pembuat catatan |
| POST | `/counseling-notes/:noteId/followups` | ❌ | ❌ | ✅ | ✅ | ❌ | |

## 7. Notifikasi dan biometrik

Belum dipakai frontend, kecuali penanganan SSE di `src/lib/api.ts`.

| Method | Path | Sis | GM | GW | BK | Adm | Catatan |
| --- | --- | --- | --- | --- | --- | --- | --- |
| GET | `/notifications` | 🔒 | 🔒 | 🔒 | 🔒 | 🔒 | C: milik pengguna login |
| POST | `/notifications/:notificationId/read` | 🔒 | 🔒 | 🔒 | 🔒 | 🔒 | Hanya pemilik notifikasi |
| POST | `/notifications` | ❌ | ❌ | ❌ | ❌ | ❌ | Pengirimnya sistem |
| POST | `/fingerprint/identify` | ❌ | ❌ | ❌ | ❌ | ❌ | Dipakai mesin; kemungkinan autentikasi `deviceKey`, bukan role |
| POST | `/fingerprint/enroll` | ❌ | ❌ | ❌ | ❌ | ✅ | Mendaftarkan template ke `externalUserId` (NIS/NIP) |
| POST | `/fingerprint/enroll/raw` | ❌ | ❌ | ❌ | ❌ | ✅ | Versi binary |
| GET | `/fingerprint/latest` | ❌ | ❌ | ❌ | ❌ | ✅ | Scan terakhir |
| GET | `/fingerprint/stream` | ❌ | ❌ | ❌ | ❌ | ✅ | SSE realtime |

## Ringkasan per role

- **siswa**: `auth/*`, baca `classes`, `subjects`, `schedules`, `teaching-assignments`, `assignments`, `quizzes`, `passing-grades`; baca data sendiri pada `students/:id`, `reports/attendance`, `quiz-attempts`; mengerjakan quiz (`attempts`, `answers`, `submit`). Ditolak pada seluruh endpoint tulis akademik, bank soal, nilai, dan konseling.
- **guru_mapel**: semua yang dimiliki siswa untuk baca, ditambah bank soal, quiz, tugas, penilaian, koreksi essay, laporan, `students`.
- **guru_wali**: sama dengan guru_mapel, ditambah konseling (bersama BK) dan hasil minat bakat.
- **guru_bk**: sama dengan guru_mapel, ditambah konseling dan hasil minat bakat.
- **admin**: seluruh endpoint manajemen (`users`, `classes`, `subjects`, `students` PATCH, `teaching-assignments`, `schedules`, `settings`, `devices`, `password-reset`) dan semua yang bisa dilakukan guru.

## Memelihara dokumen ini

- Tambah endpoint baru ke tabel yang sesuai saat collection diperbarui. Cantumkan sumber hak aksesnya.
- Saat backend mengonfirmasi atau menolak sebuah baris, ubah ❔ atau hasil tebakan menjadi nilai pasti dan perbarui [`notes/BACKEND.md`](../notes/BACKEND.md).
- Route frontend baru harus masuk ke `TeacherGuard`, `StudentGuard`, atau `AdminGuard`; sesuaikan matriks bila endpoint yang dipanggil berubah.
