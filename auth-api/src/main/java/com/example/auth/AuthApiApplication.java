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

@SpringBootApplication
@RestController
public class AuthApiApplication {

    private final String dbPath;
    private final String jdbcUrl;

    public AuthApiApplication() {
        String envPath = System.getenv("DB_PATH");
        if (envPath != null && !envPath.isBlank()) {
            this.dbPath = envPath;
        } else {
            this.dbPath = "/app/data/auth.db";
        }

        File parent = new File(this.dbPath).getParentFile();
        if (parent != null && !parent.exists()) {
            parent.mkdirs();
        }
        this.jdbcUrl = "jdbc:sqlite:" + this.dbPath;
    }

    public static void main(String[] args) {
        SpringApplication.run(AuthApiApplication.class, args);
    }

    @PostConstruct
    public void initDatabase() throws SQLException {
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

    @GetMapping("/health")
    public ResponseEntity health() {
        Map<String, Object> body = new HashMap<>();
        body.put("status", "UP");
        body.put("service", "auth-api");
        body.put("database", dbPath);
        return ResponseEntity.ok(body);
    }

    @PostMapping("/auth/register")
    public ResponseEntity register(@RequestBody LoginRequest req) {
        Map<String, Object> body = new HashMap<>();
        if (req == null || req.getEmail() == null || req.getPassword() == null) {
            body.put("message", "email y password requeridos");
            return ResponseEntity.badRequest().body(body);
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
    public ResponseEntity login(@RequestBody LoginRequest req) {
        boolean isValid = false;
        String email = (req != null && req.getEmail() != null) ? req.getEmail() : "";
        String password = (req != null && req.getPassword() != null) ? req.getPassword() : "";
        Map<String, Object> body = new HashMap<>();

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