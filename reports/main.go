package main

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/golang-jwt/jwt/v5"
)

const userIDCtxKey = "userId"

// Структура для хранения данных отчета
type UserProsthesisReport struct {
	UserID             string    `json:"user_id"`
	ProsthesisID       string    `json:"prosthesis_id"`
	ReportDate         time.Time `json:"report_date"`
	UsageCount         uint32    `json:"usage_count"`
	TotalUsageMinutes  uint32    `json:"total_usage_minutes"`
	AvgBatteryLevel    float32   `json:"avg_battery_level"`
	CommandsExecuted   uint32    `json:"commands_executed"`
	LastActivity       time.Time `json:"last_activity"`
	DataPeriodStart    time.Time `json:"data_period_start"`
	DataPeriodEnd      time.Time `json:"data_period_end"`
	CreatedAt          time.Time `json:"created_at"`
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set("Access-Control-Max-Age", "3600")

		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func reportsHandler(conn clickhouse.Conn) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userId := r.Context().Value(userIDCtxKey).(string)
		if userId == "" {
			http.Error(w, "userId not present", http.StatusInternalServerError)
			return
		}
		slog.InfoContext(r.Context(), "preparing report for user", "userId", userId)

		// SQL запрос для получения данных по userId
		query := `
			SELECT
				user_id,
				prosthesis_id,
				report_date,
				usage_count,
				total_usage_minutes,
				avg_battery_level,
				commands_executed,
				last_activity,
				data_period_start,
				data_period_end,
				created_at
			FROM user_prosthesis_reports
			WHERE user_id = ?
			ORDER BY report_date DESC
		`

		// Выполняем запрос к ClickHouse
		rows, err := conn.Query(r.Context(), query, userId)
		if err != nil {
			http.Error(w, fmt.Sprintf("Query error: %v", err), http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		// Собираем результаты
		var reports []UserProsthesisReport
		for rows.Next() {
			var report UserProsthesisReport
			err := rows.Scan(
				&report.UserID,
				&report.ProsthesisID,
				&report.ReportDate,
				&report.UsageCount,
				&report.TotalUsageMinutes,
				&report.AvgBatteryLevel,
				&report.CommandsExecuted,
				&report.LastActivity,
				&report.DataPeriodStart,
				&report.DataPeriodEnd,
				&report.CreatedAt,
			)
			if err != nil {
				slog.ErrorContext(r.Context(), "row scan failed", "error", err)
				http.Error(w, "db query failed", http.StatusInternalServerError)
				return
			}
			reports = append(reports, report)
		}

		// Проверяем ошибки итерации
		if err := rows.Err(); err != nil {
			slog.ErrorContext(r.Context(), "rows contain errors", "error", err)
			http.Error(w, "db query failed", http.StatusInternalServerError)
			return
		}

		// Устанавливаем заголовок Content-Type
		w.Header().Set("Content-Type", "application/json")

		// Кодируем результат в JSON и отправляем
		if err := json.NewEncoder(w).Encode(reports); err != nil {
			slog.ErrorContext(r.Context(), "encoding failed", "error", err)
			http.Error(w, "", http.StatusInternalServerError)
			return
		}
	}
}

func authMiddleware(publicKey *rsa.PublicKey, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if authHeader == "" {
			slog.ErrorContext(r.Context(), "Authorization header not provided")
			http.Error(w, "Authorization header required", http.StatusUnauthorized)
			return
		}

		token, found := strings.CutPrefix(authHeader, "Bearer ")
		if !found {
			slog.ErrorContext(r.Context(), "token not found after cutting Bearer")
			http.Error(w, "token not found in Authorization header", http.StatusUnauthorized)
			return
		}

		jwtToken, err := jwt.ParseWithClaims(token, &jwt.MapClaims{}, func(t *jwt.Token) (any, error) {
			if _, ok := t.Method.(*jwt.SigningMethodRSA); !ok {
				return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
			}
			return publicKey, nil
		})
		if err != nil {
			slog.ErrorContext(r.Context(), "parsing token failed", "error", err)
			http.Error(w, "invalid token", http.StatusUnauthorized)
			return
		}
		if !jwtToken.Valid {
			slog.ErrorContext(r.Context(), "token is not valid", "error", err)
			http.Error(w, "invalid token", http.StatusUnauthorized)
			return
		}
		subject, err := jwtToken.Claims.GetSubject()
		if err != nil {
			slog.ErrorContext(r.Context(), "getting subject failed", "error", err)
			http.Error(w, "invalid token", http.StatusUnauthorized)
			return
		}
		if subject == "" {
			slog.ErrorContext(r.Context(), "subject not present", "error", err)
			http.Error(w, "invalid token", http.StatusUnauthorized)
			return
		}

		ctx := context.WithValue(r.Context(), userIDCtxKey, subject)
		r = r.WithContext(ctx)
		next.ServeHTTP(w, r)
	})
}

func parseRSAPublicKey(publicKeyStr string) (*rsa.PublicKey, error) {
	// Пробуем декодировать как PEM
	block, _ := pem.Decode([]byte(publicKeyStr))
	if block != nil {
		if block.Type != "PUBLIC KEY" && block.Type != "RSA PUBLIC KEY" {
			return nil, fmt.Errorf("invalid PEM block type: %s", block.Type)
		}
		publicKeyStr = string(block.Bytes)
	}

	// Пробуем декодировать как base64 (если пришло из JWKS)
	decoded, err := base64.StdEncoding.DecodeString(publicKeyStr)
	if err == nil {
		publicKeyStr = string(decoded)
	}

	// Парсим публичный ключ
	pub, err := x509.ParsePKIXPublicKey([]byte(publicKeyStr))
	if err != nil {
		// Пробуем другой формат
		pub, err = x509.ParsePKCS1PublicKey([]byte(publicKeyStr))
		if err != nil {
			return nil, fmt.Errorf("failed to parse public key: %v", err)
		}
	}

	rsaPub, ok := pub.(*rsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("not an RSA public key")
	}

	return rsaPub, nil
}

func main() {
	// Настройка подключения к ClickHouse
	conn, err := clickhouse.Open(&clickhouse.Options{
		Addr: []string{os.Getenv("CLICKHOUSE_URL")},
		Auth: clickhouse.Auth{
			Database: os.Getenv("CLICKHOUSE_DATABASE"),
			Username: os.Getenv("CLICKHOUSE_USERNAME"),
			Password: os.Getenv("CLICKHOUSE_PASSWORD"),
		},
		DialTimeout: 5 * time.Second,
		Settings: clickhouse.Settings{
			"max_execution_time": 30,
		},
		Compression: &clickhouse.Compression{
			Method: clickhouse.CompressionLZ4,
		},
	})
	if err != nil {
		slog.Error("connection to clickhouse failed", "error", err)
		return
	}

	// Проверяем соединение
	ctx := context.Background()
	if err := conn.Ping(ctx); err != nil {
		slog.ErrorContext(ctx, "ping to clickhouse failed", "error", err)
		return
	}

	slog.InfoContext(ctx, "clickhouse connection established")

	protectedMux := http.NewServeMux()
	protectedMux.HandleFunc("GET /reports", reportsHandler(conn))

	// Настраиваем HTTP сервер
	pk, err := parseRSAPublicKey(os.Getenv("AUTH_RSA_PUBLIC_KEY"))
	if err != nil {
		slog.Error("parsing public key failed", "error", err)
		return
	}
	http.Handle("/", corsMiddleware(authMiddleware(pk, protectedMux)))

	portEnv := os.Getenv("APP_PORT")
	if portEnv == "" {
		slog.Error("application port not configured")
		return
	}
	port, err := strconv.Atoi(portEnv)
	if err != nil {
		slog.Error("port environment variable converting to integer failed", "error", err)
	}

	slog.InfoContext(ctx, "server starting", "port", port)
	if err := http.ListenAndServe(fmt.Sprintf(":%d", port), nil); err != nil {
		slog.Error("server failed", "error", err)
	}
}