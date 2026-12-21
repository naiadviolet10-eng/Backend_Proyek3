package main

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Resep AI yang menempel ke sebuah menu
type ResepTaut struct {
	ResepID  int
	Nama     string
	MenuID   int
	MenuNama string
}

// Jumlah menu per kelompok, untuk empat kartu filter
func dbHitungMenu(ctx context.Context) (map[string]int, error) {
	rows, err := db.Query(ctx, `SELECT kelompok, COUNT(*) FROM menu GROUP BY kelompok`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	hasil := make(map[string]int, len(daftarKelompok))
	for _, k := range daftarKelompok {
		hasil[k] = 0
	}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		hasil[k] = n
	}
	return hasil, rows.Err()
}

// Kolom gizi disimpan langsung pada tabel menu dan nilainya per porsi.
const kolomMenu = `
	id, nama, COALESCE(deskripsi,''), kelompok,
	COALESCE(sasaran_detail,''), porsi,
	COALESCE(kalori,0), COALESCE(protein,0), COALESCE(lemak,0),
	COALESCE(karbohidrat,0), COALESCE(zat_besi,0), COALESCE(seng,0),
	COALESCE(vitamin_a,0), COALESCE(vitamin_c,0),
	COALESCE(NULLIF(gambar_content_type,''), CASE WHEN COALESCE(octet_length(gambar), 0) > 0 THEN 'image/jpeg' ELSE '' END),
	COALESCE(gambar_url,'')
`

func scanMenu(row interface{ Scan(...any) error }, m *Menu) error {
	return row.Scan(
		&m.ID, &m.Nama, &m.Deskripsi, &m.Kelompok, &m.SasaranDetail, &m.Porsi,
		&m.Kalori, &m.Protein, &m.Lemak, &m.Karbohidrat,
		&m.ZatBesi, &m.Seng, &m.VitaminA, &m.VitaminC,
		&m.GambarContentType, &m.GambarURL,
	)
}

// Daftar menu. kelompok kosong = semua kelompok.
func dbSemuaMenu(ctx context.Context, kelompok string) ([]Menu, error) {
	rows, err := db.Query(ctx, `
		SELECT `+kolomMenu+`
		FROM menu
		WHERE ($1::text = '' OR kelompok = $1::text)
		ORDER BY nama`, kelompok)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	hasil := make([]Menu, 0)
	for rows.Next() {
		var m Menu
		if err := scanMenu(rows, &m); err != nil {
			return nil, err
		}
		hasil = append(hasil, m)
	}
	return hasil, rows.Err()
}

func dbMenuByID(ctx context.Context, id int) (Menu, error) {
	var m Menu
	err := scanMenu(db.QueryRow(ctx, `
		SELECT `+kolomMenu+`
		FROM menu
		WHERE id=$1`, id), &m)
	return m, err
}

func dbTambahMenu(ctx context.Context, m Menu) error {
	_, err := db.Exec(ctx, `
		INSERT INTO menu (
			nama, deskripsi, kelompok, sasaran_detail, porsi,
			kalori, protein, lemak, karbohidrat,
			zat_besi, seng, vitamin_a, vitamin_c,
			gambar, gambar_content_type, gambar_url
		)
		VALUES (
			$1, $2, $3, NULLIF($4,''), $5,
			$6, $7, $8, $9, $10, $11, $12, $13, $14, NULLIF($15,''), $16
		)`,
		m.Nama, m.Deskripsi, m.Kelompok, m.SasaranDetail, m.Porsi,
		m.Kalori, m.Protein, m.Lemak, m.Karbohidrat,
		m.ZatBesi, m.Seng, m.VitaminA, m.VitaminC,
		m.Gambar, m.GambarContentType, m.GambarURL,
	)
	return err
}

func dbUbahMenu(ctx context.Context, m Menu) error {
	tag, err := db.Exec(ctx, `
		UPDATE menu
		SET nama=$1,
			deskripsi=$2,
			kelompok=$3,
			sasaran_detail=NULLIF($4,''),
			porsi=$5,
			kalori=$6,
			protein=$7,
			lemak=$8,
			karbohidrat=$9,
			zat_besi=$10,
			seng=$11,
			vitamin_a=$12,
			vitamin_c=$13,
			gambar=COALESCE($14::bytea, gambar),
			gambar_content_type=COALESCE(NULLIF($15, ''), gambar_content_type),
			gambar_url=COALESCE(NULLIF($16, ''), gambar_url)
		WHERE id=$17`,
		m.Nama, m.Deskripsi, m.Kelompok, m.SasaranDetail, m.Porsi,
		m.Kalori, m.Protein, m.Lemak, m.Karbohidrat,
		m.ZatBesi, m.Seng, m.VitaminA, m.VitaminC,
		m.Gambar, m.GambarContentType, m.GambarURL, m.ID,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

func dbMenuGambarByID(ctx context.Context, id int) ([]byte, string, error) {
	var gambar []byte
	var contentType string
	err := db.QueryRow(ctx, `
		SELECT gambar, COALESCE(gambar_content_type, '')
		FROM menu
		WHERE id=$1`, id).Scan(&gambar, &contentType)
	return gambar, contentType, err
}

func dbHapusMenu(ctx context.Context, id int) error {
	// Relasi resep AI tetap mengikuti aturan foreign key yang sudah ada.
	_, err := db.Exec(ctx, `DELETE FROM menu WHERE id=$1`, id)
	return err
}

// Semua resep yang sudah menempel ke sebuah menu (dibuat AI, hanya dibaca)
func dbResepTaut(ctx context.Context) ([]ResepTaut, error) {
	rows, err := db.Query(ctx, `
		SELECT r.id, r.nama, r.menu_id, m.nama
		FROM resep r
		JOIN menu m ON m.id = r.menu_id
		ORDER BY r.nama`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	hasil := make([]ResepTaut, 0)
	for rows.Next() {
		var t ResepTaut
		if err := rows.Scan(&t.ResepID, &t.Nama, &t.MenuID, &t.MenuNama); err != nil {
			return nil, err
		}
		hasil = append(hasil, t)
	}
	return hasil, rows.Err()
}