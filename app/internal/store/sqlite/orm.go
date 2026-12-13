package sqlite

import (
	"context"
	"fmt"
	"sync"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var queryBuilder = sync.OnceValue(func() *gorm.DB {
	db, err := gorm.Open(sqlite.Dialector{DriverName: "sqlite", DSN: ":memory:"}, &gorm.Config{
		SkipDefaultTransaction: true,
		Logger:                 logger.Discard,
		NowFunc:                func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		panic(fmt.Sprintf("open query builder: %v", err))
	}
	return db
})

func bind(pool gorm.ConnPool) *gorm.DB {
	session := queryBuilder().Session(&gorm.Session{NewDB: true, Context: context.Background()})
	session.Statement.ConnPool = pool
	return session
}
