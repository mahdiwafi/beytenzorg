package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		fmt.Println("connect:", err)
		return
	}
	defer pool.Close()
	var nullable string
	_ = pool.QueryRow(ctx, `SELECT is_nullable FROM information_schema.columns WHERE table_name='beys' AND column_name='photo'`).Scan(&nullable)
	fmt.Println("beys.photo is_nullable =", nullable)
	var blade, ratchet, bit string
	rows, _ := pool.Query(ctx, `SELECT id, type FROM parts WHERE enabled ORDER BY type, name LIMIT 30`)
	for rows.Next() {
		var id, t string
		rows.Scan(&id, &t)
		switch t {
		case "blade":
			if blade == "" { blade = id }
		case "ratchet":
			if ratchet == "" { ratchet = id }
		case "bit":
			if bit == "" { bit = id }
		}
	}
	rows.Close()
	reg := "78385c952866515f90042807218d940a" // leftover deck-3 reg from earlier failed run
	if reg == "" { fmt.Println("no reg"); return }
	_, err = pool.Exec(ctx, `INSERT INTO beys (id, registration_id, blade_id, ratchet_id, bit_id, source, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		"probe_"+fmt.Sprint(time.Now().UnixNano()), reg, blade, ratchet, bit, "participant", time.Now())
	fmt.Printf("insert err: %v\n", err)
	// delete the probe row if it landed
	_, _ = pool.Exec(ctx, `DELETE FROM beys WHERE id LIKE 'probe_%'`)
}
