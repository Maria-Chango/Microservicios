package main

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type Order struct {
	ID        int     `json:"id"`
	Customer  string  `json:"customer"`
	Total     float64 `json:"total"`
	Status    string  `json:"status"`
	CreatedAt string  `json:"created_at"`
}

type CreateOrderInput struct {
	Customer string  `json:"customer"`
	Total    float64 `json:"total"`
	Status   string  `json:"status"`
}

type UpdateStatusInput struct {
	Status string `json:"status"`
}

var db *sql.DB

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func initDB() error {
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "/app/data/orders.db"
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return err
	}

	var err error
	db, err = sql.Open("sqlite3", dbPath)
	if err != nil {
		return err
	}

	query := `
	CREATE TABLE IF NOT EXISTS orders (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		customer TEXT NOT NULL,
		total REAL NOT NULL,
		status TEXT NOT NULL,
		created_at TEXT NOT NULL
	);`
	_, err = db.Exec(query)
	return err
}

func ordersHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := db.Query("SELECT id, customer, total, status, created_at FROM orders")
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		defer rows.Close()

		orders := []Order{}
		for rows.Next() {
			var o Order
			if err := rows.Scan(&o.ID, &o.Customer, &o.Total, &o.Status, &o.CreatedAt); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			orders = append(orders, o)
		}
		writeJSON(w, http.StatusOK, orders)

	case http.MethodPost:
		var input CreateOrderInput
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
			return
		}
		if strings.TrimSpace(input.Customer) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "customer es obligatorio"})
			return
		}
		status := input.Status
		if strings.TrimSpace(status) == "" {
			status = "PENDIENTE"
		}
		createdAt := time.Now().UTC().Format(time.RFC3339)

		res, err := db.Exec(
			"INSERT INTO orders (customer, total, status, created_at) VALUES (?, ?, ?, ?)",
			input.Customer, input.Total, status, createdAt,
		)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		id, _ := res.LastInsertId()
		writeJSON(w, http.StatusCreated, Order{
			ID:        int(id),
			Customer:  input.Customer,
			Total:     input.Total,
			Status:    status,
			CreatedAt: createdAt,
		})

	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Método no permitido"})
	}
}

func orderByIDHandler(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/orders/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ID inválido"})
		return
	}

	id, err := strconv.Atoi(parts[0])
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ID debe ser numérico"})
		return
	}

	// Soporta PUT o PATCH en /orders/{id} o /orders/{id}/status
	isStatusRoute := len(parts) == 2 && parts[1] == "status"

	switch r.Method {
	case http.MethodGet:
		if isStatusRoute {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Usa PUT o PATCH para actualizar estado"})
			return
		}
		var o Order
		err := db.QueryRow(
			"SELECT id, customer, total, status, created_at FROM orders WHERE id = ?", id,
		).Scan(&o.ID, &o.Customer, &o.Total, &o.Status, &o.CreatedAt)
		if err == sql.ErrNoRows {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Pedido no encontrado"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, o)

	case http.MethodPut, http.MethodPatch:
		var input UpdateStatusInput
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || strings.TrimSpace(input.Status) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "status es obligatorio"})
			return
		}
		res, err := db.Exec("UPDATE orders SET status = ? WHERE id = ?", input.Status, id)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		rowsAffected, _ := res.RowsAffected()
		if rowsAffected == 0 {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Pedido no encontrado"})
			return
		}

		var o Order
		_ = db.QueryRow(
			"SELECT id, customer, total, status, created_at FROM orders WHERE id = ?", id,
		).Scan(&o.ID, &o.Customer, &o.Total, &o.Status, &o.CreatedAt)
		writeJSON(w, http.StatusOK, o)

	case http.MethodDelete:
		res, err := db.Exec("DELETE FROM orders WHERE id = ?", id)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		rowsAffected, _ := res.RowsAffected()
		if rowsAffected == 0 {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Pedido no encontrado"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"message": "Pedido eliminado", "id": id})

	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Método no permitido"})
	}
}

func main() {
	if err := initDB(); err != nil {
		log.Fatal("Error inicializando SQLite:", err)
	}
	defer db.Close()

	http.HandleFunc("/orders", ordersHandler)
	http.HandleFunc("/orders/", orderByIDHandler)

	log.Println("Orders API escuchando en :8002")
	log.Fatal(http.ListenAndServe(":8002", nil))
}
