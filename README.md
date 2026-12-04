# Arquitectura de Microservicios en Local (Docker Compose) y AWS (ECR, ECS Fargate y DynamoDB)

Este proyecto reúne cuatro microservicios independientes (`users-api`, `auth-api`, `orders-api` y `products-api`) escritos en Python, Java, Go y JavaScript. Cada servicio usa **SQLite** en el entorno local mediante **Docker Compose** y **Amazon DynamoDB** en **AWS ECS con Fargate** mediante variables de entorno (`DB_ENGINE`, `DYNAMODB_TABLE` y `AWS_REGION`), sin mantener bases de datos compartidas ni duplicar el código de las APIs.

## Servicios, puertos y bases de datos

| Microservicio | Lenguaje / Runtime | Puerto | Base SQLite local | Tabla en DynamoDB (`us-east-1`) |
| :--- | :--- | :---: | :--- | :--- |
| `users-api` | Python | `8000` | `users.db` | `users_table` |
| `auth-api` | Java 17 (Spring Boot) | `8001` | `auth.db` | `auth_table` |
| `orders-api` | Go | `8002` | `orders.db` | `orders_table` |
| `products-api` | JavaScript (Node.js 20) | `8003` | `products.db` | `products_table` |

## Estructura del repositorio

- `users-api/`: API en Python, `requirements.txt` y `Dockerfile`.
- `auth-api/`: API en Java (`AuthApiApplication.java`), `pom.xml` y `Dockerfile`.
- `orders-api/`: API en Go (`main.go`), `go.mod` y `Dockerfile`.
- `products-api/`: API en JavaScript (`server.js`), `package.json` y `Dockerfile`.
- `docker-compose.yml`: levanta los cuatro microservicios en local con volúmenes independientes para persistir cada SQLite.
- `*-taskdef.json`: definiciones de tarea/contenedor de referencia para ECS Fargate (con `DB_ENGINE=dynamodb`, tabla asignada y logs hacia `/ecs/proyecto-apis`).
- `.gitignore`: evita subir dependencias, carpetas de compilación, archivos `.db` locales y secretos.

## 1. Ejecución local con Docker Compose (SQLite)

Con Docker Desktop en ejecución, abre una terminal en la raíz del proyecto y levanta los cuatro microservicios usando SQLite (sin forzar `DB_ENGINE=dynamodb`):

docker compose up --build

Una vez iniciados, cada API queda disponible en su puerto local (`http://localhost:8000` a `http://localhost:8003`) guardando sus datos en su propio volumen de Docker.

Para detener los contenedores conservando los datos en los volúmenes:

docker compose down

Si necesitas borrar también los volúmenes y empezar desde cero:

docker compose down -v

## 2. Despliegue en AWS (ECR, ECS Fargate y DynamoDB)

Sigue estos pasos en la región `us-east-1`:

1. **Crear las tablas en Amazon DynamoDB:** crea cuatro tablas independientes (`users_table`, `auth_table`, `orders_table` y `products_table`) con su clave de partición correspondiente y los atributos que requiere cada microservicio.
2. **Crear repositorios en Amazon ECR:** crea un repositorio ECR por microservicio (`users-api`, `auth-api`, `orders-api` y `products-api`).
3. **Autenticar Docker, construir, etiquetar y subir las imágenes:** inicia sesión en ECR desde la terminal con AWS CLI, construye cada imagen desde su carpeta (`.\users-api`, `.\auth-api`, `.\orders-api`, `.\products-api`), etiquérala con la URI de su repositorio ECR y súbela con `docker push`.
4. **Configurar IAM y Security Group:**
   - Asigna un **Task Role** a las tareas con permisos para leer y escribir únicamente en la tabla DynamoDB correspondiente a cada microservicio.
   - Asigna un **Task Execution Role** con permisos para descargar imágenes desde ECR y enviar logs a CloudWatch (`/ecs/proyecto-apis`).
   - Configura el Security Group de las tareas permitiendo tráfico entrante en los puertos `8000`, `8001`, `8002` y `8003` según el servicio.
5. **Crear el clúster, Task Definitions y Servicios Fargate:**
   - Crea el clúster ECS (por ejemplo `microservices-cluster`).
   - Crea una definición de tarea por microservicio apuntando a su imagen en ECR y configurando las variables de entorno:
     - `DB_ENGINE=dynamodb`
     - `DYNAMODB_TABLE=<users_table | auth_table | orders_table | products_table>`
     - `AWS_REGION=us-east-1`
   - Crea cuatro servicios ECS con tipo de lanzamiento `FARGATE` (`desired count = 1`) y asigna IP pública si vas a consumirlos directamente sin balanceador de carga.

## 3. Validación de la arquitectura en AWS

Para comprobar que el despliegue está operativo:

- Verifica en ECS que los cuatro servicios tengan tareas en estado `RUNNING` y despliegue `COMPLETED`.
- Consulta la IP pública de cada tarea activa en ejecución y prueba los endpoints de cada API en su puerto (`8000` usuarios, `8001` auth/login, `8002` pedidos, `8003` productos).
- Confirma con `aws dynamodb scan` (o desde la consola de DynamoDB) que los registros creados aparecen en la tabla correspondiente y que permanecen incluso después de forzar un nuevo despliegue o reiniciar la tarea.
- Revisa los logs de ejecución de los contenedores en CloudWatch Logs (`/ecs/proyecto-apis`).

## 4. Seguridad y limpieza de recursos

- No subas claves de acceso de AWS (`AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY`), contraseñas ni archivos sensibles al repositorio. En AWS, las tareas obtienen acceso a DynamoDB mediante su rol IAM.
- Al terminar tus pruebas o tu presentación, escala los servicios a `0` o elimina los servicios, tareas, clúster ECS, repositorios ECR y tablas DynamoDB que ya no necesites para evitar costos innecesarios.