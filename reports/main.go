package main

import (
	"bytes"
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

	minio "github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"golang.org/x/sync/singleflight"
)

const userIDCtxKey = "userId"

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

var genGroup singleflight.Group

func newMinioClient() (*minio.Client, string, error) {
	endpoint := os.Getenv("MINIO_ENDPOINT")
	access := os.Getenv("MINIO_ACCESS_KEY")
	secret := os.Getenv("MINIO_SECRET_KEY")
	bucket := os.Getenv("MINIO_BUCKET")
	secure := os.Getenv("MINIO_SECURE") == "true"

	if endpoint == "" || access == "" || secret == "" || bucket == "" {
		return nil, "", fmt.Errorf("minio configuration missing")
	}

	client, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(access, secret, ""),
		Secure: secure,
	})
	if err != nil {
		return nil, "", err
	}

	ctx := context.Background()
	exists, err := client.BucketExists(ctx, bucket)
	if err != nil {
		return client, bucket, err
	}
	if !exists {
		_ = client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{})
	}

	return client, bucket, nil
}

func reportsHandler(
    conn clickhouse.Conn,
    minioClient *minio.Client,
    bucket string,
	cdnPublicURL string,
) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        ctx := r.Context()
        userId := ctx.Value(userIDCtxKey).(string)

        if userId == "" {
            http.Error(w, "userId missing", http.StatusUnauthorized)
            return
        }

        // --- 1. определяем период (пример: текущий месяц)
        now := time.Now().UTC()
        periodStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
        periodEnd := periodStart.AddDate(0, 1, 0).Add(-time.Second)

        startStr := periodStart.Format("20060102")
        endStr := periodEnd.Format("20060102")

        objectKey := fmt.Sprintf(
            "reports/%s/period_%s_%s.json",
            userId,
            startStr,
            endStr,
        )

        // --- 2. CACHE HIT: проверяем S3
        _, err := minioClient.StatObject(ctx, bucket, objectKey, minio.StatObjectOptions{})
        if err == nil {
            // ✅ объект уже есть → сразу отдаём CDN URL
            cdnURL := fmt.Sprintf(
                "%s/%s",
                strings.TrimRight(cdnPublicURL, "/"),
                objectKey,
            )

            slog.Info("report cache hit", "user", userId, "key", objectKey)

            w.Header().Set("Content-Type", "application/json")
            json.NewEncoder(w).Encode(map[string]string{
                "url": cdnURL,
                "cached": "true",
            })
            return
        }

        // --- 3. CACHE MISS → идём в ClickHouse
        slog.Info("report cache miss, generating", "user", userId)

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
              AND report_date >= ?
              AND report_date <= ?
            ORDER BY report_date DESC
        `

        rows, err := conn.Query(ctx, query, userId, periodStart, periodEnd)
        if err != nil {
            http.Error(w, "db query failed", http.StatusInternalServerError)
            return
        }
        defer rows.Close()

        var reports []UserProsthesisReport
        for rows.Next() {
            var r UserProsthesisReport
            if err := rows.Scan(
                &r.UserID,
                &r.ProsthesisID,
                &r.ReportDate,
                &r.UsageCount,
                &r.TotalUsageMinutes,
                &r.AvgBatteryLevel,
                &r.CommandsExecuted,
                &r.LastActivity,
                &r.DataPeriodStart,
                &r.DataPeriodEnd,
                &r.CreatedAt,
            ); err != nil {
                http.Error(w, "row scan failed", http.StatusInternalServerError)
                return
            }
            reports = append(reports, r)
        }

        // --- 4. сериализуем отчёт
        data, err := json.MarshalIndent(reports, "", "  ")
        if err != nil {
            http.Error(w, "json marshal failed", http.StatusInternalServerError)
            return
        }

        // --- 5. кладём в S3 (кэш)
        _, err = minioClient.PutObject(
            ctx,
            bucket,
            objectKey,
            bytes.NewReader(data),
            int64(len(data)),
            minio.PutObjectOptions{
                ContentType: "application/json",
                CacheControl: "public, max-age=31536000, immutable",
            },
        )
        if err != nil {
            http.Error(w, "s3 upload failed", http.StatusInternalServerError)
            return
        }

        // --- 6. возвращаем CDN URL
        cdnURL := fmt.Sprintf(
            "%s/%s",
            strings.TrimRight(cdnPublicURL, "/"),
            objectKey,
        )

        w.Header().Set("Content-Type", "application/json")
        json.NewEncoder(w).Encode(map[string]string{
            "url": cdnURL,
            "cached": "false",
        })
    }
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
	block, _ := pem.Decode([]byte(publicKeyStr))
	if block != nil {
		if block.Type != "PUBLIC KEY" && block.Type != "RSA PUBLIC KEY" {
			return nil, fmt.Errorf("invalid PEM block type: %s", block.Type)
		}
		publicKeyStr = string(block.Bytes)
	}

	decoded, err := base64.StdEncoding.DecodeString(publicKeyStr)
	if err == nil {
		publicKeyStr = string(decoded)
	}

	pub, err := x509.ParsePKIXPublicKey([]byte(publicKeyStr))
	if err != nil {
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

	ctx := context.Background()
	if err := conn.Ping(ctx); err != nil {
		slog.ErrorContext(ctx, "ping to clickhouse failed", "error", err)
		return
	}

	slog.InfoContext(ctx, "clickhouse connection established")

	// MinIO client init
	minioClient, bucket, err := newMinioClient()
	if err != nil {
		slog.Error("minio client init failed", "error", err)
		return
	}

	protectedMux := http.NewServeMux()

	cdnBase := os.Getenv("CDN_BASE_URL")
	if cdnBase == "" {
		slog.Error("CDN_BASE_URL env not set")
		return
	}

	protectedMux.HandleFunc("/reports", reportsHandler(conn, minioClient, bucket, cdnBase))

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
		return
	}

	slog.InfoContext(ctx, "server starting", "port", port)
	if err := http.ListenAndServe(fmt.Sprintf(":%d", port), nil); err != nil {
		slog.Error("server failed", "error", err)
	}
}
