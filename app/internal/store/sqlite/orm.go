package sqlite

import (
	"context"
	"fmt"
	"sync"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// queryBuilder is the GORM session factory every store binds to its own
// connection or transaction. The store opens SQLite itself; GORM only builds
// statements. Opening the factory reads nothing but the version of the linked
// SQLite, so a failure is a broken build rather than a runtime condition.
var queryBuilder = sync.OnceValue(func() *gorm.DB {
	db, err := gorm.Open(sqlite.Dialector{DriverName: "sqlite", DSN: ":memory:"}, &gorm.Config{
		// The store decides what runs in a transaction.
		SkipDefaultTransaction: true,
		// Statements carry the owner's data, so they are not logged.
		Logger: logger.Discard,
	})
	if err != nil {
		panic(fmt.Sprintf("open query builder: %v", err))
	}
	return db
})

// optional stores an empty text as NULL.
func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

// bind returns a query builder that runs on pool.
func bind(pool gorm.ConnPool) *gorm.DB {
	// A session with a context owns its statement, so setting the pool does not
	// change the factory.
	session := queryBuilder().Session(&gorm.Session{NewDB: true, Context: context.Background()})
	session.Statement.ConnPool = pool
	return session
}
