# API Auth - Core Banking Syariah

Microservice autentikasi untuk sistem Core Banking Syariah. Ditulis dalam Go (Golang) dengan pendekatan *zero-framework* (hanya menggunakan standard library `net/http`). Service ini mengelola login, validasi sesi, dan logout untuk seluruh portal (admin maupun mobile).

---

## Fitur Utama

- **Login:** Autentikasi user berdasarkan username dan password (SHA-256 hash). Mengembalikan session token dengan masa berlaku 12 jam.
- **Validasi Sesi (`/api/auth/me`):** Memverifikasi Bearer Token dan mengembalikan informasi user yang sedang aktif, termasuk `customer_id` jika user memiliki role `CUSTOMER`.
- **Logout:** Menghapus session token dari database untuk mengakhiri sesi pengguna.
- **Health Check:** Endpoint `/health` yang memverifikasi koneksi database, cocok digunakan sebagai Kubernetes liveness/readiness probe.
- **Auto-Migrate:** Secara otomatis membuat database dan menjalankan migrasi skema dari file `schema.sql` saat aplikasi pertama kali dijalankan.
- **CORS Middleware:** Mendukung cross-origin request dari portal frontend (admin dan mobile).

---

## Teknologi Yang Digunakan

- **Bahasa:** Go 1.22
- **HTTP Server:** `net/http` (standard library, tanpa framework eksternal)
- **Database Driver:** `github.com/go-sql-driver/mysql` v1.8.1
- **Database:** MySQL / MariaDB
- **Autentikasi:** Session-based token (random 32-byte hex), disimpan di tabel `sessions`
- **Password Hashing:** SHA-256

---

## Struktur File

```
api-auth/
├── main.go          # Seluruh logika aplikasi (routes, handlers, middleware, migrasi)
├── go.mod           # Go module definition & dependencies
├── .env             # Konfigurasi environment lokal
└── README.md        # Dokumentasi
```

---

## Konfigurasi Environment Variables

Buat file `.env` di direktori `api-auth/` atau set variabel lingkungan secara langsung. Berikut daftar variabel yang didukung:

| Variabel | Default | Deskripsi |
|---|---|---|
| `AUTH_PORT` | `8101` | Port HTTP server yang digunakan |
| `DB_HOST` | `127.0.0.1` | Hostname database MySQL |
| `DB_PORT` | `3306` | Port database MySQL |
| `DB_USER` | `root` | Username database |
| `DB_PASSWORD` | `root` | Password database |
| `DB_NAME` | `core_banking_syariah` | Nama database yang digunakan |
| `SCHEMA_PATH` | *(auto-detect)* | Path ke file `schema.sql` untuk migrasi. Jika tidak diset, akan mencari di `../database/schema.sql` atau `database/schema.sql` |

Contoh file `.env`:

```env
AUTH_PORT=8101
DB_HOST=127.0.0.1
DB_PORT=3306
DB_USER=root
DB_PASSWORD=root
DB_NAME=core_banking_syariah
```

---

## Panduan Setup & Instalasi

Langkah-langkah untuk menjalankan proyek di lingkungan lokal:

### 1. Prasyarat (Prerequisites)
- **Go** versi 1.22 atau lebih baru
- **MySQL** atau **MariaDB** yang sudah berjalan dan dapat diakses
- File `schema.sql` yang berisi skema database (biasanya berada di `../database/schema.sql` relatif terhadap direktori `api-auth`)

### 2. Pindah ke Direktori Proyek
```bash
cd api-auth
```

### 3. Unduh Dependencies
```bash
go mod download
```

### 4. Siapkan File `.env`
Buat file `.env` atau set environment variable sesuai konfigurasi database Anda (lihat tabel di atas).

### 5. Jalankan Aplikasi
```bash
go run main.go
```

Jika berhasil, akan muncul log:
```
api-auth listening on :8101
```

> [!NOTE]
> Saat pertama kali dijalankan, aplikasi akan otomatis membuat database (jika belum ada) dan menjalankan migrasi skema dari `schema.sql`.

---

## API Endpoints

### `GET /health`
Health check endpoint. Mengembalikan status koneksi database.

**Response (200):**
```json
{ "status": "ok", "service": "api-auth" }
```

**Response (503 - DB unreachable):**
```json
{ "status": "error", "service": "api-auth", "db": "error message" }
```

---

### `POST /api/auth/login`
Melakukan autentikasi user dan mengembalikan session token.

**Request Body:**
```json
{
  "username": "admin",
  "password": "Admin123!"
}
```

**Response (200):**
```json
{
  "token": "a1b2c3d4e5f6...",
  "user": {
    "id": 1,
    "username": "admin",
    "role": "ADMIN"
  }
}
```

Untuk user dengan role `CUSTOMER`, response akan menyertakan `customer_id`:
```json
{
  "token": "a1b2c3d4e5f6...",
  "user": {
    "id": 2,
    "username": "nasabah001",
    "role": "CUSTOMER",
    "customer_id": 1
  }
}
```

**Response (401):**
```json
{ "error": "invalid username or password" }
```

---

### `GET /api/auth/me`
Mengambil data user berdasarkan session token yang aktif.

**Header:**
```
Authorization: Bearer <token>
```

**Response (200):**
```json
{
  "id": 1,
  "username": "admin",
  "role": "ADMIN"
}
```

**Response (401):**
```json
{ "error": "invalid or expired token" }
```

---

### `GET /api/auth/logout`
Menghapus sesi pengguna dari database.

**Header:**
```
Authorization: Bearer <token>
```

**Response (200):**
```json
{ "status": "ok" }
```

---

## Panduan Pengujian

### Pengujian dengan cURL

**Login:**
```bash
curl -X POST http://localhost:8101/api/auth/login \
  -H "Content-Type: application/json" \
  -d '{"username":"admin","password":"Admin123!"}'
```

**Cek user aktif:**
```bash
curl http://localhost:8101/api/auth/me \
  -H "Authorization: Bearer <token-dari-login>"
```

**Logout:**
```bash
curl http://localhost:8101/api/auth/logout \
  -H "Authorization: Bearer <token-dari-login>"
```

**Health check:**
```bash
curl http://localhost:8101/health
```
