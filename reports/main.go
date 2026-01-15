package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
)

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

func reportsHandler(conn clickhouse.Conn) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userId := r.URL.Query().Get("userId")
		if userId == "" {
			http.Error(w, "Missing userId parameter", http.StatusBadRequest)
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

	// Настраиваем HTTP сервер
	http.HandleFunc("GET /reports", reportsHandler(conn))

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