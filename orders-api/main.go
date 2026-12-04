package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

type Order struct {
	ID        int     `json:"id"`
	Customer  string  `json:"customer"`
	Total     float64 `json:"total"`
	Status    string  `json:"status"`
	CreatedAt string  `json:"created_at"`
}

type dynamoOrderItem struct {
	ID        string  `dynamodbav:"id"`
	Customer  string  `dynamodbav:"customer"`
	Total     float64 `dynamodbav:"total"`
	Status    string  `dynamodbav:"status"`
	CreatedAt string  `dynamodbav:"created_at"`
}

type CreateOrderInput struct {
	Customer string  `json:"customer"`
	Total    float64 `json:"total"`
	Status   string  `json:"status"`
}

type UpdateStatusInput struct {
	Status string `json:"status"`
}

var (
	db          *sql.DB
	ddbClient   *dynamodb.Client
	dbEngine    string
	dynamoTable string
)

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func initDB() error {
	dbEngine = strings.ToLower(strings.TrimSpace(os.Getenv("DB_ENGINE")))
	if dbEngine == "" {
		dbEngine = "sqlite"
	}

	if dbEngine == "dynamodb" {
		dynamoTable = strings.TrimSpace(os.Getenv("DYNAMODB_TABLE"))
		if dynamoTable == "" {
			dynamoTable = "orders_table"
		}
		region := strings.TrimSpace(os.Getenv("AWS_REGION"))
		if region == "" {
			region = "us-east-1"
		}
		cfg, err := config.LoadDefaultConfig(context.Background(), config.WithRegion(region))
		if err != nil {
			return err
		}
		ddbClient = dynamodb.NewFromConfig(cfg)
		return nil
	}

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

func scanDynamoOrders(ctx context.Context) ([]Order, error) {
	out, err := ddbClient.Scan(ctx, &dynamodb.ScanInput{
		TableName: aws.String(dynamoTable),
	})
	if err != nil {
		return nil, err
	}

	var rawItems []dynamoOrderItem
	if err := attributevalue.UnmarshalListOfMaps(out.Items, &rawItems); err != nil {
		return nil, err
	}

	orders := make([]Order, 0, len(rawItems))
	for _, item := range rawItems {
		numID, err := strconv.Atoi(item.ID)
		if err != nil {
			continue
		}
		orders = append(orders, Order{
			ID:        numID,
			Customer:  item.Customer,
			Total:     item.Total,
			Status:    item.Status,
			CreatedAt: item.CreatedAt,
		})
	}
	sort.Slice(orders, func(i, j int) bool {
		return orders[i].ID < orders[j].ID
	})
	return orders, nil
}

func nextDynamoOrderID(ctx context.Context) (int, error) {
	orders, err := scanDynamoOrders(ctx)
	if err != nil {
		return 0, err
	}
	maxID := 0
	for _, o := range orders {
		if o.ID > maxID {
			maxID = o.ID
		}
	}
	return maxID + 1, nil
}

func ordersHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	switch r.Method {
	case http.MethodGet:
		if dbEngine == "dynamodb" {
			orders, err := scanDynamoOrders(ctx)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, orders)
			return
		}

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

		if dbEngine == "dynamodb" {
			newID, err := nextDynamoOrderID(ctx)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			item := dynamoOrderItem{
				ID:        strconv.Itoa(newID),
				Customer:  input.Customer,
				Total:     input.Total,
				Status:    status,
				CreatedAt: createdAt,
			}
			av, err := attributevalue.MarshalMap(item)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			_, err = ddbClient.PutItem(ctx, &dynamodb.PutItemInput{
				TableName: aws.String(dynamoTable),
				Item:      av,
			})
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusCreated, Order{
				ID:        newID,
				Customer:  input.Customer,
				Total:     input.Total,
				Status:    status,
				CreatedAt: createdAt,
			})
			return
		}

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
	ctx := r.Context()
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

	isStatusRoute := len(parts) == 2 && parts[1] == "status"

	switch r.Method {
	case http.MethodGet:
		if isStatusRoute {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Usa PUT o PATCH para actualizar estado"})
			return
		}
		if dbEngine == "dynamodb" {
			out, err := ddbClient.GetItem(ctx, &dynamodb.GetItemInput{
				TableName: aws.String(dynamoTable),
				Key: map[string]types.AttributeValue{
					"id": &types.AttributeValueMemberS{Value: strconv.Itoa(id)},
				},
			})
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			if len(out.Item) == 0 {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "Pedido no encontrado"})
				return
			}
			var raw dynamoOrderItem
			_ = attributevalue.UnmarshalMap(out.Item, &raw)
			writeJSON(w, http.StatusOK, Order{
				ID:        id,
				Customer:  raw.Customer,
				Total:     raw.Total,
				Status:    raw.Status,
				CreatedAt: raw.CreatedAt,
			})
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

		if dbEngine == "dynamodb" {
			out, err := ddbClient.GetItem(ctx, &dynamodb.GetItemInput{
				TableName: aws.String(dynamoTable),
				Key: map[string]types.AttributeValue{
					"id": &types.AttributeValueMemberS{Value: strconv.Itoa(id)},
				},
			})
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			if len(out.Item) == 0 {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "Pedido no encontrado"})
				return
			}
			var raw dynamoOrderItem
			_ = attributevalue.UnmarshalMap(out.Item, &raw)
			raw.Status = input.Status
			av, _ := attributevalue.MarshalMap(raw)
			_, err = ddbClient.PutItem(ctx, &dynamodb.PutItemInput{
				TableName: aws.String(dynamoTable),
				Item:      av,
			})
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, Order{
				ID:        id,
				Customer:  raw.Customer,
				Total:     raw.Total,
				Status:    raw.Status,
				CreatedAt: raw.CreatedAt,
			})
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
		if dbEngine == "dynamodb" {
			out, err := ddbClient.DeleteItem(ctx, &dynamodb.DeleteItemInput{
				TableName: aws.String(dynamoTable),
				Key: map[string]types.AttributeValue{
					"id": &types.AttributeValueMemberS{Value: strconv.Itoa(id)},
				},
				ReturnValues: types.ReturnValueAllOld,
			})
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			if len(out.Attributes) == 0 {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "Pedido no encontrado"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"message": "Pedido eliminado", "id": id})
			return
		}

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
		log.Fatal("Error inicializando base de datos:", err)
	}
	if db != nil {
		defer db.Close()
	}

	http.HandleFunc("/orders", ordersHandler)
	http.HandleFunc("/orders/", orderByIDHandler)

	log.Println("Orders API escuchando en :8002")
	log.Fatal(http.ListenAndServe(":8002", nil))
}
