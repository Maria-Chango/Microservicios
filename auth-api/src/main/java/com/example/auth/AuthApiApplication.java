package com.example.auth;

import jakarta.annotation.PostConstruct;
import org.springframework.boot.SpringApplication;
import org.springframework.boot.autoconfigure.SpringBootApplication;
import org.springframework.http.HttpStatus;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RestController;
import software.amazon.awssdk.regions.Region;
import software.amazon.awssdk.services.dynamodb.DynamoDbClient;
import software.amazon.awssdk.services.dynamodb.model.AttributeValue;
import software.amazon.awssdk.services.dynamodb.model.PutItemRequest;
import software.amazon.awssdk.services.dynamodb.model.ScanRequest;
import software.amazon.awssdk.services.dynamodb.model.ScanResponse;

import java.io.File;
import java.sql.Connection;
import java.sql.DriverManager;
import java.sql.PreparedStatement;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.sql.Statement;
import java.time.Instant;
import java.util.HashMap;
import java.util.Map;
import java.util.UUID;

@SpringBootApplication
@RestController
public class AuthApiApplication {

    private final String dbEngine;
    private final String dynamoTable;
    private final String awsRegion;
    private final String dbPath;
    private final String jdbcUrl;
    private final DynamoDbClient dynamoClient;

    public AuthApiApplication() {
        String envEngine = System.getenv("DB_ENGINE");
        this.dbEngine = (envEngine != null && !envEngine.isBlank()) ? envEngine.trim().toLowerCase() : "sqlite";

        String envTable = System.getenv("DYNAMODB_TABLE");
        this.dynamoTable = (envTable != null && !envTable.isBlank()) ? envTable.trim() : "auth_table";

        String envRegion = System.getenv("AWS_REGION");
        this.awsRegion = (envRegion != null && !envRegion.isBlank()) ? envRegion.trim() : "us-east-1";

        String envPath = System.getenv("DB_PATH");
        this.dbPath = (envPath != null && !envPath.isBlank()) ? envPath : "/app/data/auth.db";

        if ("dynamodb".equals(this.dbEngine)) {
            this.dynamoClient = DynamoDbClient.builder().region(Region.of(this.awsRegion)).build();
            this.jdbcUrl = null;
        } else {
            this.dynamoClient = null;
            File parent = new File(this.dbPath).getParentFile();
            if (parent != null && !parent.exists()) {
                parent.mkdirs();
            }
            this.jdbcUrl = "jdbc:sqlite:" + this.dbPath;
        }
    }

    public static void main(String[] args) {
        SpringApplication.run(AuthApiApplication.class, args);
    }

    @PostConstruct
    public void initDatabase() throws SQLException {
        if ("dynamodb".equals(dbEngine)) {
            if (!credentialExists("admin@example.com")) {
                Map<String, AttributeValue> item = new HashMap<>();
                item.put("id", AttributeValue.builder().s("cred-admin").build());
                item.put("record_type", AttributeValue.builder().s("credential").build());
                item.put("email", AttributeValue.builder().s("admin@example.com").build());
                item.put("password", AttributeValue.builder().s("123456").build());
                dynamoClient.putItem(PutItemRequest.builder().tableName(dynamoTable).item(item).build());
            }
            return;
        }

        try (Connection conn = DriverManager.getConnection(jdbcUrl);
             Statement stmt = conn.createStatement()) {
            stmt.execute(
                "CREATE TABLE IF NOT EXISTS auth_credentials (" +
                "id INTEGER PRIMARY KEY AUTOINCREMENT, " +
                "email TEXT NOT NULL UNIQUE, " +
                "password TEXT NOT NULL)"
            );
            stmt.execute(
                "CREATE TABLE IF NOT EXISTS auth_logs (" +
                "id INTEGER PRIMARY KEY AUTOINCREMENT, " +
                "email TEXT NOT NULL, " +
                "valid INTEGER NOT NULL, " +
                "attempted_at TEXT NOT NULL)"
            );
            stmt.execute(
                "INSERT OR IGNORE INTO auth_credentials (email, password) " +
                "VALUES ('admin@example.com', '123456')"
            );
        }
    }

    private boolean credentialExists(String email) {
        ScanResponse res = dynamoClient.scan(ScanRequest.builder().tableName(dynamoTable).build());
        for (Map<String, AttributeValue> item : res.items()) {
            String type = item.containsKey("record_type") ? item.get("record_type").s() : "credential";
            String itemEmail = item.containsKey("email") ? item.get("email").s() : "";
            if ("credential".equals(type) && email.equals(itemEmail)) {
                return true;
            }
        }
        return false;
    }

    private boolean verifyCredential(String email, String password) {
        ScanResponse res = dynamoClient.scan(ScanRequest.builder().tableName(dynamoTable).build());
        for (Map<String, AttributeValue> item : res.items()) {
            String type = item.containsKey("record_type") ? item.get("record_type").s() : "credential";
            String itemEmail = item.containsKey("email") ? item.get("email").s() : "";
            String itemPass = item.containsKey("password") ? item.get("password").s() : "";
            if ("credential".equals(type) && email.equals(itemEmail) && password.equals(itemPass)) {
                return true;
            }
        }
        return false;
    }

    private void saveLoginLog(String email, boolean valid) {
        Map<String, AttributeValue> logItem = new HashMap<>();
        logItem.put("id", AttributeValue.builder().s("log-" + UUID.randomUUID()).build());
        logItem.put("record_type", AttributeValue.builder().s("login_log").build());
        logItem.put("email", AttributeValue.builder().s(email).build());
        logItem.put("valid", AttributeValue.builder().n(valid ? "1" : "0").build());
        logItem.put("attempted_at", AttributeValue.builder().s(Instant.now().toString()).build());
        dynamoClient.putItem(PutItemRequest.builder().tableName(dynamoTable).item(logItem).build());
    }

    @GetMapping("/health")
    public ResponseEntity<Map<String, Object>> health() {
        Map<String, Object> body = new HashMap<>();
        body.put("status", "UP");
        body.put("service", "auth-api");
        body.put("dbEngine", dbEngine);
        body.put("database", "dynamodb".equals(dbEngine) ? dynamoTable : dbPath);
        return ResponseEntity.ok(body);
    }

    @PostMapping("/auth/register")
    public ResponseEntity<Map<String, Object>> register(@RequestBody LoginRequest req) {
        Map<String, Object> body = new HashMap<>();
        if (req == null || req.getEmail() == null || req.getPassword() == null) {
            body.put("message", "email y password requeridos");
            return ResponseEntity.badRequest().body(body);
        }

        if ("dynamodb".equals(dbEngine)) {
            if (credentialExists(req.getEmail())) {
                body.put("message", "El correo ya existe o hubo un error");
                return ResponseEntity.status(HttpStatus.BAD_REQUEST).body(body);
            }
            Map<String, AttributeValue> item = new HashMap<>();
            item.put("id", AttributeValue.builder().s("cred-" + UUID.randomUUID()).build());
            item.put("record_type", AttributeValue.builder().s("credential").build());
            item.put("email", AttributeValue.builder().s(req.getEmail()).build());
            item.put("password", AttributeValue.builder().s(req.getPassword()).build());
            dynamoClient.putItem(PutItemRequest.builder().tableName(dynamoTable).item(item).build());
            body.put("message", "Credencial registrada");
            body.put("email", req.getEmail());
            return ResponseEntity.status(HttpStatus.CREATED).body(body);
        }

        try (Connection conn = DriverManager.getConnection(jdbcUrl);
             PreparedStatement ps = conn.prepareStatement(
                     "INSERT INTO auth_credentials (email, password) VALUES (?, ?)")) {
            ps.setString(1, req.getEmail());
            ps.setString(2, req.getPassword());
            ps.executeUpdate();
            body.put("message", "Credencial registrada");
            body.put("email", req.getEmail());
            return ResponseEntity.status(HttpStatus.CREATED).body(body);
        } catch (SQLException e) {
            body.put("message", "El correo ya existe o hubo un error");
            return ResponseEntity.status(HttpStatus.BAD_REQUEST).body(body);
        }
    }

    @PostMapping("/auth/login")
    public ResponseEntity<Map<String, Object>> login(@RequestBody LoginRequest req) {
        boolean isValid = false;
        String email = (req != null && req.getEmail() != null) ? req.getEmail() : "";
        String password = (req != null && req.getPassword() != null) ? req.getPassword() : "";
        Map<String, Object> body = new HashMap<>();

        if ("dynamodb".equals(dbEngine)) {
            try {
                isValid = verifyCredential(email, password);
                saveLoginLog(email, isValid);
            } catch (Exception e) {
                body.put("valid", false);
                body.put("message", "Error al consultar DynamoDB");
                return ResponseEntity.status(HttpStatus.INTERNAL_SERVER_ERROR).body(body);
            }
        } else {
            try (Connection conn = DriverManager.getConnection(jdbcUrl)) {
                try (PreparedStatement check = conn.prepareStatement(
                        "SELECT id FROM auth_credentials WHERE email = ? AND password = ?")) {
                    check.setString(1, email);
                    check.setString(2, password);
                    try (ResultSet rs = check.executeQuery()) {
                        isValid = rs.next();
                    }
                }

                try (PreparedStatement log = conn.prepareStatement(
                        "INSERT INTO auth_logs (email, valid, attempted_at) VALUES (?, ?, ?)")) {
                    log.setString(1, email);
                    log.setInt(2, isValid ? 1 : 0);
                    log.setString(3, Instant.now().toString());
                    log.executeUpdate();
                }
            } catch (SQLException e) {
                body.put("valid", false);
                body.put("message", "Error al consultar auth.db");
                return ResponseEntity.status(HttpStatus.INTERNAL_SERVER_ERROR).body(body);
            }
        }

        body.put("valid", isValid);
        body.put("email", email);
        if (isValid) {
            body.put("message", "Credenciales validas");
            return ResponseEntity.ok(body);
        }

        body.put("message", "Credenciales invalidas");
        return ResponseEntity.status(HttpStatus.UNAUTHORIZED).body(body);
    }

    public static class LoginRequest {
        private String email;
        private String password;

        public String getEmail() {
            return email;
        }

        public void setEmail(String email) {
            this.email = email;
        }

        public String getPassword() {
            return password;
        }

        public void setPassword(String password) {
            this.password = password;
        }
    }
}
