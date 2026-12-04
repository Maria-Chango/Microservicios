import os
import sqlite3
from pathlib import Path
import boto3
from boto3.dynamodb.conditions import Attr
from fastapi import FastAPI, HTTPException
from pydantic import BaseModel

DB_ENGINE = os.getenv("DB_ENGINE", "sqlite").strip().lower()
AWS_REGION = os.getenv("AWS_REGION", "us-east-1")
DYNAMODB_TABLE = os.getenv("DYNAMODB_TABLE", "users_table")
DB_PATH = os.getenv("DB_PATH", "/app/data/users.db")

app = FastAPI(title="Users API")

if DB_ENGINE == "dynamodb":
    dynamodb = boto3.resource("dynamodb", region_name=AWS_REGION)
    users_table = dynamodb.Table(DYNAMODB_TABLE)
else:
    Path(DB_PATH).parent.mkdir(parents=True, exist_ok=True)


def get_conn():
    conn = sqlite3.connect(DB_PATH)
    conn.row_factory = sqlite3.Row
    return conn


@app.on_event("startup")
def init_db():
    if DB_ENGINE == "dynamodb":
        users_table.load()
        return
    with get_conn() as conn:
        conn.execute(
            """
            CREATE TABLE IF NOT EXISTS users (
                id INTEGER PRIMARY KEY AUTOINCREMENT,
                name TEXT NOT NULL,
                email TEXT NOT NULL UNIQUE,
                password TEXT NOT NULL
            )
            """
        )
        conn.commit()


class UserIn(BaseModel):
    name: str
    email: str
    password: str


class UserUpdate(BaseModel):
    name: str | None = None
    email: str | None = None
    password: str | None = None


def _next_user_id() -> str:
    response = users_table.scan(
        ProjectionExpression="#uid",
        ExpressionAttributeNames={"#uid": "id"},
    )
    items = response.get("Items", [])
    while "LastEvaluatedKey" in response:
        response = users_table.scan(
            ProjectionExpression="#uid",
            ExpressionAttributeNames={"#uid": "id"},
            ExclusiveStartKey=response["LastEvaluatedKey"],
        )
        items.extend(response.get("Items", []))
    numeric_ids = []
    for item in items:
        raw_id = item.get("id")
        if raw_id is not None and str(raw_id).isdigit():
            numeric_ids.append(int(str(raw_id)))
    max_id = max(numeric_ids, default=0)
    return str(max_id + 1)


def _email_exists(email: str, exclude_id: str | None = None) -> bool:
    filter_expr = Attr("email").eq(email)
    response = users_table.scan(FilterExpression=filter_expr)
    for item in response.get("Items", []):
        if exclude_id is None or str(item.get("id")) != str(exclude_id):
            return True
    return False


def _public_user(item: dict) -> dict:
    raw_id = item["id"]
    formatted_id = int(raw_id) if str(raw_id).isdigit() else raw_id
    return {
        "id": formatted_id,
        "name": item["name"],
        "email": item["email"],
    }


@app.post("/users", status_code=201)
def create_user(user: UserIn):
    if DB_ENGINE == "dynamodb":
        if _email_exists(user.email):
            raise HTTPException(status_code=400, detail="El correo ya está registrado")
        new_id = _next_user_id()
        record = {
            "id": new_id,
            "name": user.name,
            "email": user.email,
            "password": user.password,
        }
        users_table.put_item(Item=record)
        return _public_user(record)

    try:
        with get_conn() as conn:
            cur = conn.execute(
                "INSERT INTO users (name, email, password) VALUES (?, ?, ?)",
                (user.name, user.email, user.password),
            )
            conn.commit()
            row = conn.execute(
                "SELECT id, name, email FROM users WHERE id = ?", (cur.lastrowid,)
            ).fetchone()
            return dict(row)
    except sqlite3.IntegrityError:
        raise HTTPException(status_code=400, detail="El correo ya está registrado")


@app.get("/users")
def list_users():
    if DB_ENGINE == "dynamodb":
        response = users_table.scan()
        items = response.get("Items", [])
        items.sort(key=lambda x: int(str(x["id"])) if str(x["id"]).isdigit() else 0)
        return [_public_user(item) for item in items]

    with get_conn() as conn:
        rows = conn.execute("SELECT id, name, email FROM users").fetchall()
        return [dict(r) for r in rows]


@app.get("/users/{user_id}")
def get_user(user_id: int):
    if DB_ENGINE == "dynamodb":
        res = users_table.get_item(Key={"id": str(user_id)})
        item = res.get("Item")
        if not item:
            raise HTTPException(status_code=404, detail="Usuario no encontrado")
        return _public_user(item)

    with get_conn() as conn:
        row = conn.execute(
            "SELECT id, name, email FROM users WHERE id = ?", (user_id,)
        ).fetchone()
        if not row:
            raise HTTPException(status_code=404, detail="Usuario no encontrado")
        return dict(row)


@app.put("/users/{user_id}")
def update_user(user_id: int, payload: UserUpdate):
    if DB_ENGINE == "dynamodb":
        str_id = str(user_id)
        res = users_table.get_item(Key={"id": str_id})
        existing = res.get("Item")
        if not existing:
            raise HTTPException(status_code=404, detail="Usuario no encontrado")

        name = payload.name if payload.name is not None else existing["name"]
        email = payload.email if payload.email is not None else existing["email"]
        password = payload.password if payload.password is not None else existing["password"]

        if _email_exists(email, exclude_id=str_id):
            raise HTTPException(status_code=400, detail="El correo ya está en uso")

        updated = {
            "id": str_id,
            "name": name,
            "email": email,
            "password": password,
        }
        users_table.put_item(Item=updated)
        return _public_user(updated)

    with get_conn() as conn:
        existing = conn.execute(
            "SELECT id, name, email, password FROM users WHERE id = ?", (user_id,)
        ).fetchone()
        if not existing:
            raise HTTPException(status_code=404, detail="Usuario no encontrado")

        name = payload.name if payload.name is not None else existing["name"]
        email = payload.email if payload.email is not None else existing["email"]
        password = payload.password if payload.password is not None else existing["password"]

        try:
            conn.execute(
                "UPDATE users SET name = ?, email = ?, password = ? WHERE id = ?",
                (name, email, password, user_id),
            )
            conn.commit()
        except sqlite3.IntegrityError:
            raise HTTPException(status_code=400, detail="El correo ya está en uso")

        row = conn.execute(
            "SELECT id, name, email FROM users WHERE id = ?", (user_id,)
        ).fetchone()
        return dict(row)


@app.delete("/users/{user_id}")
def delete_user(user_id: int):
    if DB_ENGINE == "dynamodb":
        res = users_table.delete_item(Key={"id": str(user_id)}, ReturnValues="ALL_OLD")
        if not res.get("Attributes"):
            raise HTTPException(status_code=404, detail="Usuario no encontrado")
        return {"message": "Usuario eliminado", "id": user_id}

    with get_conn() as conn:
        cur = conn.execute("DELETE FROM users WHERE id = ?", (user_id,))
        conn.commit()
        if cur.rowcount == 0:
            raise HTTPException(status_code=404, detail="Usuario no encontrado")
        return {"message": "Usuario eliminado", "id": user_id}