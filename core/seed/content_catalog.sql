-- Course catalogue and administrative requirements (landing page, RAG sync).
-- Executed by seed.SeedContent (core/seed/content.go) only while courses / mechanisms are
-- empty, so it fills a fresh database and never touches one with real rows.
-- Explicit ids; the seeder moves each identity sequence past them afterwards.
-- Instructor names match core/seed/seed.go so the two line up by name.

-- ── Courses & Pricing (Epic 2) ──────────────────────────────  ~50 programs
-- Every duration is a number of sessions ('N Pertemuan'); the catalogue no
-- longer sells by the month. duration_value (the number the quota rules
-- read) is taken from the text below, and the Go gateway then renders
-- hours-based categories as 'N Pertemuan (N Jam)' when it boots.
INSERT INTO courses (id, category, program_type, specifics, duration, price, registration_fee, remarks) VALUES
-- Mengemudi (1–12)
( 1, 'Mengemudi', 'Reguler', 'Manual - Avanza/Xenia', '10 Pertemuan', 1500000, 200000, 'Belum termasuk SIM & Sertifikat'),
( 2, 'Mengemudi', 'Reguler', 'Matic - Avanza/Xenia', '10 Pertemuan', 1600000, 200000, 'Belum termasuk SIM & Sertifikat'),
( 3, 'Mengemudi', 'Weekend', 'Manual - Avanza/Xenia', '10 Pertemuan', 1800000, 200000, 'Belum termasuk SIM & Sertifikat'),
( 4, 'Mengemudi', 'Weekend', 'Matic - Avanza/Xenia', '10 Pertemuan', 1900000, 200000, 'Belum termasuk SIM & Sertifikat'),
( 5, 'Mengemudi', 'Reguler', 'Hybrid - Avanza/Xenia', '10 Pertemuan', 2000000, 200000, 'Manual + Matic'),
( 6, 'Mengemudi', 'Privat', 'Manual - Avanza/Xenia', '10 Pertemuan', 2500000, 200000, 'Jadwal fleksibel 1-on-1'),
( 7, 'Mengemudi', 'Privat', 'Matic - Avanza/Xenia', '10 Pertemuan', 2600000, 200000, 'Jadwal fleksibel 1-on-1'),
( 8, 'Mengemudi', 'Kilat', 'Manual - Avanza/Xenia', '5 Pertemuan', 1200000, 200000, 'Untuk yang sudah bisa dasar'),
( 9, 'Mengemudi', 'Kilat', 'Matic - Avanza/Xenia', '5 Pertemuan', 1300000, 200000, 'Untuk yang sudah bisa dasar'),
(10, 'Mengemudi', 'Reguler', 'Manual - Truk/Pickup', '12 Pertemuan', 2800000, 250000, 'Persiapan SIM B1'),
(11, 'Mengemudi', 'Reguler', 'Matic - City Car', '8 Pertemuan', 1400000, 200000, 'Brio/Agya/Ayla'),
(12, 'Mengemudi', 'Plus SIM', 'Manual - Avanza/Xenia', '10 Pertemuan', 2200000, 200000, 'Termasuk pengurusan SIM A'),
-- Menjahit (13–18)
(13, 'Menjahit', 'Reguler', 'Dasar', '3 Pertemuan', 1200000, 150000, 'Termasuk bahan praktik'),
(14, 'Menjahit', 'Reguler', 'Mahir', '6 Pertemuan', 2200000, 150000, 'Termasuk bahan praktik & sertifikat'),
(15, 'Menjahit', 'Reguler', 'Bordir Komputer', '2 Pertemuan', 1800000, 150000, 'Mesin bordir disediakan'),
(16, 'Menjahit', 'Reguler', 'Butik & Konveksi', '4 Pertemuan', 2500000, 150000, 'Manajemen produksi pakaian'),
(17, 'Menjahit', 'Reguler', 'Pola Busana', '2 Pertemuan', 1000000, 150000, 'Teknik membuat pola'),
(18, 'Menjahit', 'Reguler', 'Tas & Aksesoris', '1 Pertemuan', 700000, 100000, 'Kerajinan kain'),
-- Komputer (19–26)
(19, 'Komputer', 'Reguler', 'Microsoft Office', '2 Pertemuan', 800000, 100000, 'Word, Excel, PowerPoint'),
(20, 'Komputer', 'Reguler', 'Desain Grafis', '3 Pertemuan', 1500000, 100000, 'Photoshop, Illustrator, CorelDraw'),
(21, 'Komputer', 'Reguler', 'Akuntansi (MYOB & Accurate)', '3 Pertemuan', 1600000, 100000, 'Pembukuan digital'),
(22, 'Komputer', 'Reguler', 'Pemrograman Web Dasar', '3 Pertemuan', 2000000, 150000, 'HTML, CSS, JavaScript'),
(23, 'Komputer', 'Reguler', 'Digital Marketing', '2 Pertemuan', 1400000, 100000, 'SEO, Sosmed, Ads'),
(24, 'Komputer', 'Reguler', 'Video Editing', '2 Pertemuan', 1500000, 100000, 'Premiere & CapCut'),
(25, 'Komputer', 'Reguler', 'Teknisi Komputer & Jaringan', '3 Pertemuan', 1800000, 150000, 'Hardware & LAN'),
(26, 'Komputer', 'Reguler', 'Administrasi Perkantoran', '2 Pertemuan', 900000, 100000, 'Arsip & korespondensi'),
-- Bahasa Inggris (27–32)
(27, 'Bahasa Inggris', 'Reguler', 'Basic Level', '3 Pertemuan', 900000, 100000, 'Speaking & Grammar'),
(28, 'Bahasa Inggris', 'Reguler', 'Intermediate Level', '3 Pertemuan', 1100000, 100000, 'Conversation & Writing'),
(29, 'Bahasa Inggris', 'Reguler', 'Advanced Level', '3 Pertemuan', 1300000, 100000, 'Fluency & Academic'),
(30, 'Bahasa Inggris', 'Reguler', 'TOEFL Preparation', '2 Pertemuan', 1500000, 100000, 'Target skor 500+'),
(31, 'Bahasa Inggris', 'Reguler', 'Business English', '3 Pertemuan', 1600000, 100000, 'Korespondensi & presentasi'),
(32, 'Bahasa Inggris', 'Reguler', 'English Conversation', '2 Pertemuan', 1000000, 100000, 'Native-style practice'),
-- Bahasa Mandarin (33–36)
(33, 'Bahasa Mandarin', 'Reguler', 'HSK 1', '3 Pertemuan', 1200000, 150000, 'Dasar percakapan & karakter'),
(34, 'Bahasa Mandarin', 'Reguler', 'HSK 2', '3 Pertemuan', 1400000, 150000, 'Lanjutan percakapan & tulisan'),
(35, 'Bahasa Mandarin', 'Reguler', 'HSK 3', '4 Pertemuan', 1600000, 150000, 'Menengah'),
(36, 'Bahasa Mandarin', 'Reguler', 'HSK 4', '4 Pertemuan', 1800000, 150000, 'Menengah-atas'),
-- Tata Boga (37–39)
(37, 'Tata Boga', 'Reguler', 'Kue & Pastry', '2 Pertemuan', 1300000, 150000, 'Termasuk bahan praktik'),
(38, 'Tata Boga', 'Reguler', 'Masakan Nusantara', '2 Pertemuan', 1200000, 150000, 'Termasuk bahan praktik'),
(39, 'Tata Boga', 'Reguler', 'Barista & Kopi', '1 Pertemuan', 900000, 100000, 'Espresso & latte art'),
-- Kecantikan (40–42)
(40, 'Kecantikan', 'Reguler', 'Tata Rias / Make Up', '2 Pertemuan', 1500000, 150000, 'Termasuk kit dasar'),
(41, 'Kecantikan', 'Reguler', 'Perawatan Kulit & Spa', '3 Pertemuan', 1800000, 150000, 'Sertifikat kompetensi'),
(42, 'Kecantikan', 'Reguler', 'Hair Styling & Potong Rambut', '2 Pertemuan', 1400000, 150000, 'Praktik di model'),
-- Otomotif (43–45)
(43, 'Otomotif', 'Reguler', 'Mekanik Motor', '3 Pertemuan', 1700000, 150000, 'Mesin & kelistrikan motor'),
(44, 'Otomotif', 'Reguler', 'Mekanik Mobil', '4 Pertemuan', 2400000, 200000, 'Mesin bensin & diesel'),
(45, 'Otomotif', 'Reguler', 'Servis AC Mobil', '1 Pertemuan', 1000000, 100000, 'Diagnosa & isi freon'),
-- Las / Welding (46–47)
(46, 'Las', 'Reguler', 'Las Listrik Dasar (SMAW)', '2 Pertemuan', 1500000, 150000, 'Termasuk APD'),
(47, 'Las', 'Reguler', 'Las Argon (TIG/MIG)', '3 Pertemuan', 2200000, 150000, 'Sertifikat kompetensi'),
-- Bahasa Jepang (48–50)
(48, 'Bahasa Jepang', 'Reguler', 'Nihongo Dasar (N5)', '3 Pertemuan', 1300000, 150000, 'Hiragana, Katakana, dasar'),
(49, 'Bahasa Jepang', 'Reguler', 'Nihongo N4', '4 Pertemuan', 1600000, 150000, 'Menengah'),
(50, 'Bahasa Jepang', 'Intensif', 'Persiapan Kerja Jepang (SSW)', '6 Pertemuan', 3500000, 250000, 'Bahasa + budaya kerja');

UPDATE courses SET duration_value = substring(duration FROM '^[0-9]+')::integer
WHERE duration_value = 0 AND duration ~ '^[0-9]+';

-- ── Administrative Mechanisms (Epic 4) ──────────────────────  SIM A & C pipeline
INSERT INTO mechanisms (id, requirement_name, issuing_body, cost, notes, sort_order) VALUES
( 1, 'Sertifikat Mengemudi', 'LPK YPA Handayani', 0, 'Diberikan setelah lulus kursus', 1),
( 2, 'Surat Keterangan Sehat Jasmani', 'Puskesmas / RS', 50000, 'Berlaku 1 bulan sejak diterbitkan', 2),
( 3, 'Surat Keterangan Sehat Rohani (Psikologi)', 'Lembaga Psikologi Terakreditasi', 150000, 'Wajib untuk SIM A & SIM C', 3),
( 4, 'Pendaftaran Online (SINAR)', 'Korlantas Polri', 0, 'Daftar via aplikasi Digital Korlantas POLRI', 4),
( 5, 'Formulir Permohonan SIM', 'Satpas / Polres', 100000, 'Bawa KTP asli & fotokopi', 5),
( 6, 'Biaya PNBP SIM A Baru', 'Satpas / Polres', 120000, 'Untuk SIM A (mobil pribadi)', 6),
( 7, 'Biaya PNBP SIM C Baru', 'Satpas / Polres', 100000, 'Untuk SIM C (sepeda motor)', 7),
( 8, 'Biaya PNBP SIM B1 Baru', 'Satpas / Polres', 120000, 'Untuk SIM B1 (truk/bus)', 8),
( 9, 'Asuransi Pengemudi', 'Jasa Raharja Putera', 50000, 'Premi sekali bayar saat pendaftaran', 9),
(10, 'Ujian Teori', 'Satpas / Polres', 0, 'Materi rambu & UU lalu lintas', 10),
(11, 'Ujian Praktik', 'Satpas / Polres', 0, 'Uji manuver di lapangan', 11),
(12, 'Foto & Sidik Jari', 'Satpas / Polres', 0, 'Diambil di lokasi Satpas', 12),
(13, 'Perpanjangan SIM A', 'Satpas / SIM Keliling', 80000, 'Berlaku 5 tahun', 13),
(14, 'Perpanjangan SIM C', 'Satpas / SIM Keliling', 75000, 'Berlaku 5 tahun', 14);
