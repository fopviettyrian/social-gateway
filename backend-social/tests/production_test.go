package tests

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/joho/godotenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// TestProductionEnvironment тестирует production окружение локально
func TestProductionEnvironment(t *testing.T) {
	// Загрузка production .env
	err := godotenv.Load("../../.env.aws")
	if err != nil {
		t.Logf("⚠️  Warning: .env.aws not found, using system ENV variables")
	}

	t.Run("1_Database_Connection", testDatabaseConnection)
	t.Run("2_Redis_Connection", testRedisConnection)
	t.Run("3_Environment_Variables", testEnvironmentVariables)
	t.Run("4_File_Paths", testFilePaths)
}

func testDatabaseConnection(t *testing.T) {
	dbHost := os.Getenv("DB_HOST")
	dbPort := os.Getenv("DB_PORT")
	dbUser := os.Getenv("DB_USER")
	dbPassword := os.Getenv("DB_PASSWORD")
	dbName := os.Getenv("DB_NAME")
	dbSSLMode := os.Getenv("DB_SSL_MODE")

	if dbSSLMode == "" {
		dbSSLMode = "require"
	}
	if dbPort == "" {
		dbPort = "5432"
	}

	dsn := fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		dbHost, dbPort, dbUser, dbPassword, dbName, dbSSLMode,
	)

	t.Logf("📊 Connecting to DB: host=%s port=%s dbname=%s sslmode=%s", dbHost, dbPort, dbName, dbSSLMode)

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	require.NoError(t, err, "❌ Failed to connect to PostgreSQL")

	sqlDB, err := db.DB()
	require.NoError(t, err)
	defer sqlDB.Close()

	// Ping database
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err = sqlDB.PingContext(ctx)
	require.NoError(t, err, "❌ Failed to ping PostgreSQL")

	// Проверить таблицы
	var tableCount int64
	err = db.Raw("SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = 'public'").Scan(&tableCount).Error
	require.NoError(t, err, "❌ Failed to query tables")

	t.Logf("✅ Database connected! Tables count: %d", tableCount)
	assert.Greater(t, tableCount, int64(0), "Database should have tables")
}

func testRedisConnection(t *testing.T) {
	redisHost := os.Getenv("REDIS_HOST")
	redisPort := os.Getenv("REDIS_PORT")
	redisPassword := os.Getenv("REDIS_PASSWORD")

	if redisPort == "" {
		redisPort = "6379"
	}

	addr := fmt.Sprintf("%s:%s", redisHost, redisPort)
	t.Logf("📊 Connecting to Redis: %s", addr)

	client := redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: redisPassword,
		DB:       0,
	})
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Ping Redis
	pong, err := client.Ping(ctx).Result()
	require.NoError(t, err, "❌ Failed to ping Redis")
	assert.Equal(t, "PONG", pong)

	// Test set/get
	err = client.Set(ctx, "test_key", "test_value", 10*time.Second).Err()
	require.NoError(t, err, "❌ Failed to SET in Redis")

	val, err := client.Get(ctx, "test_key").Result()
	require.NoError(t, err, "❌ Failed to GET from Redis")
	assert.Equal(t, "test_value", val)

	// Cleanup
	client.Del(ctx, "test_key")

	t.Logf("✅ Redis connected and working!")
}

func testEnvironmentVariables(t *testing.T) {
	requiredVars := map[string]bool{
		"DB_HOST":           true,
		"DB_USER":           true,
		"DB_PASSWORD":       true,
		"DB_NAME":           true,
		"REDIS_HOST":        true,
		"REDIS_PASSWORD":    true,
		"JWT_SECRET":        true,
		"STRIPE_SECRET_KEY": false, // Optional but important
		"RESEND_API_KEY":    false,
		"GOOGLE_CLIENT_ID":  false,
		"APPLE_CLIENT_ID":   false,
	}

	var missing []string
	var optional []string

	for varName, required := range requiredVars {
		value := os.Getenv(varName)
		if value == "" {
			if required {
				missing = append(missing, varName)
				t.Logf("❌ MISSING REQUIRED: %s", varName)
			} else {
				optional = append(optional, varName)
				t.Logf("⚠️  MISSING OPTIONAL: %s", varName)
			}
		} else {
			// Показываем только первые символы для безопасности
			preview := value
			if len(value) > 10 {
				preview = value[:10] + "..."
			}
			t.Logf("✅ %s = %s", varName, preview)
		}
	}

	if len(missing) > 0 {
		t.Fatalf("❌ Missing required environment variables: %v", missing)
	}

	if len(optional) > 0 {
		t.Logf("⚠️  Optional variables not set: %v (это нормально для локального теста)", optional)
	}

	t.Logf("✅ All required environment variables are set!")
}

func testFilePaths(t *testing.T) {
	// Проверить критические пути из Dockerfile
	paths := []struct {
		path     string
		required bool
	}{
		{"/app/templates/emails/html/password-reset.html", true},
		{"/app/templates/emails/html/verification-code.html", true},
		{"/app/apple-keys/AuthKey_4QUQ4U396S.p8", false},         // May not exist in local
		{"./templates/emails/html/password-reset.html", true},    // Local path
		{"./templates/emails/html/verification-code.html", true}, // Local path
	}

	for _, p := range paths {
		if _, err := os.Stat(p.path); err == nil {
			t.Logf("✅ File exists: %s", p.path)
		} else {
			if p.required {
				t.Errorf("❌ Required file missing: %s", p.path)
			} else {
				t.Logf("⚠️  Optional file missing: %s (это нормально)", p.path)
			}
		}
	}
}

// TestHealthCheckSimulation симулирует health check
func TestHealthCheckSimulation(t *testing.T) {
	t.Log("🏥 Simulating Health Check...")

	// Проверить что можем подключиться к DB и Redis за 3 секунды (как в health check)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	done := make(chan bool, 2)
	errors := make(chan error, 2)

	// Concurrent DB check
	go func() {
		dbHost := os.Getenv("DB_HOST")
		dbPort := os.Getenv("DB_PORT")
		dbUser := os.Getenv("DB_USER")
		dbPassword := os.Getenv("DB_PASSWORD")
		dbName := os.Getenv("DB_NAME")
		dbSSLMode := os.Getenv("DB_SSL_MODE")

		if dbSSLMode == "" {
			dbSSLMode = "require"
		}
		if dbPort == "" {
			dbPort = "5432"
		}

		dsn := fmt.Sprintf(
			"host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
			dbHost, dbPort, dbUser, dbPassword, dbName, dbSSLMode,
		)

		db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
		if err != nil {
			errors <- fmt.Errorf("DB connection failed: %v", err)
			return
		}

		sqlDB, _ := db.DB()
		defer sqlDB.Close()

		if err := sqlDB.PingContext(ctx); err != nil {
			errors <- fmt.Errorf("DB ping failed: %v", err)
			return
		}

		done <- true
	}()

	// Concurrent Redis check
	go func() {
		redisHost := os.Getenv("REDIS_HOST")
		redisPort := os.Getenv("REDIS_PORT")
		redisPassword := os.Getenv("REDIS_PASSWORD")

		if redisPort == "" {
			redisPort = "6379"
		}

		client := redis.NewClient(&redis.Options{
			Addr:     fmt.Sprintf("%s:%s", redisHost, redisPort),
			Password: redisPassword,
			DB:       0,
		})
		defer client.Close()

		if _, err := client.Ping(ctx).Result(); err != nil {
			errors <- fmt.Errorf("Redis ping failed: %v", err)
			return
		}

		done <- true
	}()

	// Wait for both checks with timeout
	successCount := 0
	for i := 0; i < 2; i++ {
		select {
		case <-done:
			successCount++
		case err := <-errors:
			t.Errorf("❌ Health check component failed: %v", err)
		case <-ctx.Done():
			t.Fatalf("❌ Health check TIMEOUT! (должен завершиться за 3 секунды)")
		}
	}

	if successCount == 2 {
		t.Logf("✅ Health check would PASS (все проверки прошли за < 3 секунды)")
	} else {
		t.Errorf("❌ Health check would FAIL! Only %d/2 checks passed", successCount)
	}
}
