const express = require("express");
const fs = require("fs");
const path = require("path");
const Database = require("better-sqlite3");

const dbPath = process.env.DB_PATH || "/app/data/products.db";
fs.mkdirSync(path.dirname(dbPath), { recursive: true });

const db = new Database(dbPath);
db.exec(`
  CREATE TABLE IF NOT EXISTS products (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    price REAL NOT NULL,
    description TEXT DEFAULT '',
    stock INTEGER NOT NULL DEFAULT 0
  )
`);

const app = express();
app.use(express.json());

app.post("/products", (req, res) => {
  const { name, price, description = "", stock = 0 } = req.body;
  if (!name || price === undefined) {
    return res.status(400).json({ error: "name y price son obligatorios" });
  }
  const stmt = db.prepare(
    "INSERT INTO products (name, price, description, stock) VALUES (?, ?, ?, ?)"
  );
  const info = stmt.run(name, Number(price), description, Number(stock));
  const created = db.prepare("SELECT * FROM products WHERE id = ?").get(info.lastInsertRowid);
  return res.status(201).json(created);
});

app.get("/products", (req, res) => {
  const rows = db.prepare("SELECT * FROM products").all();
  return res.json(rows);
});

app.get("/products/:id", (req, res) => {
  const product = db.prepare("SELECT * FROM products WHERE id = ?").get(req.params.id);
  if (!product) {
    return res.status(404).json({ error: "Producto no encontrado" });
  }
  return res.json(product);
});

app.put("/products/:id", (req, res) => {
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

app.delete("/products/:id", (req, res) => {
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