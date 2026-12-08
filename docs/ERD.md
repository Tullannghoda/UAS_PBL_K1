# Entity Relationship Diagram (ERD) – BakeOrder

## 1. Deskripsi

ERD ini menggambarkan struktur database BakeOrder, khususnya modul
Order dan Production Queue berdasarkan migration `003_orders.sql`.

Database menggunakan PostgreSQL.

## 2. Diagram ERD

```mermaid
erDiagram
    CATEGORIES ||--o{ DAILY_PRODUCTION_LOADS : has
    USERS o|--o{ ORDERS : places
    USERS o|--o{ ORDERS : confirms_payment
    ORDERS ||--o{ ORDER_ITEMS : contains
    PRODUCTS ||--o{ ORDER_ITEMS : ordered
    PRODUCT_VARIANTS o|--o{ ORDER_ITEMS : variant
    ORDER_ITEMS ||--o{ ORDER_ITEM_TOPPINGS : has
    TOPPINGS ||--o{ ORDER_ITEM_TOPPINGS : selected
    ORDERS ||--o{ ORDER_STATUS_LOGS : records
    USERS o|--o{ ORDER_STATUS_LOGS : acts

    CATEGORIES {
        BIGINT id PK
    }

    USERS {
        BIGINT id PK
    }

    PRODUCTS {
        BIGINT id PK
    }

    PRODUCT_VARIANTS {
        BIGINT id PK
    }

    TOPPINGS {
        BIGINT id PK
    }

    DAILY_PRODUCTION_LOADS {
        BIGINT id PK
        DATE production_date
        BIGINT category_id FK
        INTEGER active_order_count
        INTEGER max_daily_orders
        BIGINT version
        TIMESTAMPTZ updated_at
    }

    ORDERS {
        BIGINT id PK
        VARCHAR order_code UK
        BIGINT user_id FK
        VARCHAR customer_name
        VARCHAR customer_phone
        VARCHAR order_channel
        TIMESTAMPTZ pickup_at
        TIMESTAMPTZ earliest_pickup_snapshot
        TEXT notes
        BIGINT total_price
        VARCHAR status
        VARCHAR payment_status
        VARCHAR payment_method
        BIGINT paid_amount
        BIGINT payment_confirmed_by FK
        TIMESTAMPTZ paid_at
        BIGINT version
        TIMESTAMPTZ created_at
        TIMESTAMPTZ updated_at
    }

    ORDER_ITEMS {
        BIGINT id PK
        BIGINT order_id FK
        BIGINT product_id FK
        BIGINT variant_id FK
        INTEGER quantity
        BIGINT unit_price
        BIGINT subtotal
        JSONB custom_spec
        TEXT reference_image_url
    }

    ORDER_ITEM_TOPPINGS {
        BIGINT id PK
        BIGINT order_item_id FK
        BIGINT topping_id FK
        VARCHAR topping_name
        BIGINT extra_price
    }

    ORDER_STATUS_LOGS {
        BIGINT id PK
        BIGINT order_id FK
        BIGINT actor_id FK
        VARCHAR from_status
        VARCHAR to_status
        TEXT note
        TIMESTAMPTZ created_at
    }
```

## 3. Penjelasan Relasi

| Relasi | Keterangan |
|---|---|
| Categories – Daily Production Loads | Satu kategori dapat memiliki banyak catatan kapasitas produksi harian. |
| Users – Orders | Pengguna dapat membuat banyak pesanan. |
| Users – Orders (Payment) | Pengguna dapat menjadi pihak yang mengonfirmasi pembayaran. |
| Orders – Order Items | Satu pesanan dapat memiliki banyak item. |
| Products – Order Items | Produk dapat digunakan pada banyak item pesanan. |
| Product Variants – Order Items | Varian produk dapat digunakan pada banyak item pesanan. |
| Order Items – Order Item Toppings | Satu item pesanan dapat memiliki banyak topping. |
| Toppings – Order Item Toppings | Satu topping dapat digunakan pada banyak item pesanan. |
| Orders – Order Status Logs | Satu pesanan dapat memiliki banyak riwayat perubahan status. |
| Users – Order Status Logs | Pengguna dapat menjadi aktor perubahan status. |

## 4. Aturan Database

- Setiap pesanan memiliki kode pesanan unik.
- Kuantitas item pesanan harus lebih dari nol.
- Harga dan subtotal tidak boleh negatif.
- Status pesanan dibatasi pada nilai yang ditentukan migration.
- Status pembayaran terdiri dari `unpaid`, `dp_paid`, dan `paid`.
- Penghapusan pesanan akan menghapus item, topping item, dan riwayat status terkait.
- Penghapusan user tidak menghapus pesanan atau riwayat, tetapi mengatur referensi user menjadi NULL.
- Kapasitas produksi memiliki kombinasi tanggal dan kategori yang unik.

## 5. Catatan

Tabel `users`, `categories`, `products`, `product_variants`,
dan `toppings` merupakan tabel referensi dari migration lain.

Struktur kolom tabel referensi tersebut perlu disesuaikan
dengan migration pembuat tabel aslinya.

Dokumen ini berfokus pada modul Order dan Production Queue.
