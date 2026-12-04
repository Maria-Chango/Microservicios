const express = require("express");
const fs = require("fs");
const path = require("path");
const Database = require("better-sqlite3");
const { DynamoDBClient } = require("@aws-sdk/client-dynamodb");
const {
  DynamoDBDocumentClient,
  ScanCommand,
  GetCommand,
  PutCommand,
  DeleteCommand,
} = require("@aws-sdk/lib-dynamodb");

const dbEngine = (process.env.DB_ENGINE || "sqlite").trim().toLowerCase();
const dynamoTable = (process.env.DYNAMODB_TABLE || "products_table").trim();
const awsRegion = (process.env.AWS_REGION || "us-east-1").trim();

let db = null;
let docClient = null;

if (dbEngine === "dynamodb") {
  const client = new DynamoDBClient({ region: awsRegion });
  docClient = DynamoDBDocumentClient.from(client);
} else {
  const dbPath = process.env.DB_PATH || "/app/data/products.db";
  fs.mkdirSync(path.dirname(dbPath), { recursive: true });
  db = new Database(dbPath);
  db.exec(`
    CREATE TABLE IF NOT EXISTS products (
      id INTEGER PRIMARY KEY AUTOINCREMENT,
      name TEXT NOT NULL,
      price REAL NOT NULL,
      description TEXT DEFAULT '',
      stock INTEGER NOT NULL DEFAULT 0
    )
  `);
}

function formatProduct(item) {
  const numericId = Number(item.id);
  return {
    id: Number.isNaN(numericId) ? item.id : numericId,
    name: item.name,
    price: Number(item.price),
    description: item.description ?? "",
    stock: Number(item.stock ?? 0),
  };
}

async function getAllDynamoProducts() {
  const res = await docClient.send(new ScanCommand({ TableName: dynamoTable }));
  const items = (res.Items || []).map(formatProduct);
  items.sort((a, b) => Number(a.id) - Number(b.id));
  return items;
}

const app = express();
app.use(express.json());

app.post("/products", async (req, res) => {
  const { name, price, description = "", stock = 0 } = req.body;
  if (!name || price === undefined) {
    return res.status(400).json({ error: "name y price son obligatorios" });
  }

  if (dbEngine === "dynamodb") {
    try {
      const existing = await getAllDynamoProducts();
      const maxId = existing.reduce((acc, p) => {
        const n = Number(p.id);
        return !Number.isNaN(n) && n > acc ? n : acc;
      }, 0);
      const nextId = maxId + 1;
      const record = {
        id: String(nextId),
        name,
        price: Number(price),
        description,
        stock: Number(stock),
      };
      await docClient.send(
        new PutCommand({
          TableName: dynamoTable,
          Item: record,
        })
      );
      return res.status(201).json(formatProduct(record));
    } catch (err) {
      return res.status(500).json({ error: err.message });
    }
  }

  const stmt = db.prepare(
    "INSERT INTO products (name, price, description, stock) VALUES (?, ?, ?, ?)"
  );
  const info = stmt.run(name, Number(price), description, Number(stock));
  const created = db.prepare("SELECT * FROM products WHERE id = ?").get(info.lastInsertRowid);
  return res.status(201).json(created);
});

app.get("/products", async (req, res) => {
  if (dbEngine === "dynamodb") {
    try {
      const items = await getAllDynamoProducts();
      return res.json(items);
    } catch (err) {
      return res.status(500).json({ error: err.message });
    }
  }

  const rows = db.prepare("SELECT * FROM products").all();
  return res.json(rows);
});

app.get("/products/:id", async (req, res) => {
  if (dbEngine === "dynamodb") {
    try {
      const out = await docClient.send(
        new GetCommand({
          TableName: dynamoTable,
          Key: { id: String(req.params.id) },
        })
      );
      if (!out.Item) {
        return res.status(404).json({ error: "Producto no encontrado" });
      }
      return res.json(formatProduct(out.Item));
    } catch (err) {
      return res.status(500).json({ error: err.message });
    }
  }

  const product = db.prepare("SELECT * FROM products WHERE id = ?").get(req.params.id);
  if (!product) {
    return res.status(404).json({ error: "Producto no encontrado" });
  }
  return res.json(product);
});

app.put("/products/:id", async (req, res) => {
  if (dbEngine === "dynamodb") {
    try {
      const out = await docClient.send(
        new GetCommand({
          TableName: dynamoTable,
          Key: { id: String(req.params.id) },
        })
      );
      if (!out.Item) {
        return res.status(404).json({ error: "Producto no encontrado" });
      }
      const existing = out.Item;
      const updated = {
        id: String(req.params.id),
        name: req.body.name ?? existing.name,
        price: req.body.price !== undefined ? Number(req.body.price) : Number(existing.price),
        description: req.body.description ?? existing.description ?? "",
        stock: req.body.stock !== undefined ? Number(req.body.stock) : Number(existing.stock ?? 0),
      };
      await docClient.send(
        new PutCommand({
          TableName: dynamoTable,
          Item: updated,
        })
      );
      return res.json(formatProduct(updated));
    } catch (err) {
      return res.status(500).json({ error: err.message });
    }
  }

  const existing = db.prepare("SELECT * FROM products WHERE id = ?").get(req.params.id);
  if (!existing) {
    return res.status(404).json({ error: "Producto no encontrado" });
  }
  const name = req.body.name ?? existing.name;
  const price = req.body.price !== undefined ? Number(req.body.price) : existing.price;
  const description = req.body.description ?? existing.description;
  const stock = req.body.stock !== undefined ? Number(req.body.stock) : existing.stock;

  db.prepare(
    "UPDATE products SET name = ?, price = ?, description = ?, stock = ? WHERE id = ?"
  ).run(name, price, description, stock, req.params.id);

  const updated = db.prepare("SELECT * FROM products WHERE id = ?").get(req.params.id);
  return res.json(updated);
});

app.delete("/products/:id", async (req, res) => {
  if (dbEngine === "dynamodb") {
    try {
      const out = await docClient.send(
        new DeleteCommand({
          TableName: dynamoTable,
          Key: { id: String(req.params.id) },
          ReturnValues: "ALL_OLD",
        })
      );
      if (!out.Attributes) {
        return res.status(404).json({ error: "Producto no encontrado" });
      }
      const numId = Number(req.params.id);
      return res.json({ message: "Producto eliminado", id: Number.isNaN(numId) ? req.params.id : numId });
    } catch (err) {
      return res.status(500).json({ error: err.message });
    }
  }

  const info = db.prepare("DELETE FROM products WHERE id = ?").run(req.params.id);
  if (info.changes === 0) {
    return res.status(404).json({ error: "Producto no encontrado" });
  }
  return res.json({ message: "Producto eliminado", id: Number(req.params.id) });
});

const PORT = 8003;
app.listen(PORT, () => {
  console.log(`Products API escuchando en :${PORT}`);
});