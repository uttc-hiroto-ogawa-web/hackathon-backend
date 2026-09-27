package dao

import (
	"database/sql"
	"fmt"
	"hackathon-backend/model"
	"log"
	"os"

	_ "github.com/go-sql-driver/mysql"
)

type UserDAO struct {
	db *sql.DB
}

func InitDB() *sql.DB {
	// 環境変数からDB接続情報を取得
	mysqlUser := os.Getenv("MYSQL_USER")
	mysqlPwd := os.Getenv("MYSQL_PASSWORD")
	mysqlHost := os.Getenv("MYSQL_HOST")
	mysqlDatabase := os.Getenv("MYSQL_DATABASE")

	if mysqlUser == "" || mysqlPwd == "" || mysqlHost == "" || mysqlDatabase == "" {
		log.Fatal("fail: database environment variables are not set")
	}

	connStr := fmt.Sprintf("%s:%s@%s/%s", mysqlUser, mysqlPwd, mysqlHost, mysqlDatabase)
	db, err := sql.Open("mysql", connStr)
	if err != nil {
		log.Fatal(err)
	}

	if err := db.Ping(); err != nil {
		log.Fatal(err)
	}

	log.Println("DB connected")

	return db
}

// daoを生成
func NewUserDAO(db *sql.DB) *UserDAO {
	return &UserDAO{
		db: db,
	}
}

// ユーザーを名前から検索する
func (dao *UserDAO) FindByName(name string) (*model.User, error) {
	user := &model.User{}

	err := dao.db.QueryRow(
		"SELECT id, name, age FROM users WHERE name = ?",
		name,
	).Scan(
		&user.ID,
		&user.Name,
		&user.Age,
	)

	if err != nil {
		return nil, err
	}

	return user, nil
}

// ユーザーを登録する
func (dao *UserDAO) Create(user *model.User) error {
	result, err := dao.db.Exec(
		"INSERT INTO users (name, age) VALUES (?, ?)",
		user.Name,
		user.Age,
	)
	if err != nil {
		return err
	}

	id, err := result.LastInsertId()
	if err != nil {
		return err
	}

	user.ID = int(id)

	return nil
}
