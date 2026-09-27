package main

import (
	"database/sql"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	_ "github.com/go-sql-driver/mysql"
	"github.com/joho/godotenv"
	_"github.com/gin-gonic/gin"

	"hackathon-backend/controller"
	"hackathon-backend/dao"
	"hackathon-backend/usecase"
)

func main() {
	// .envを読み込む
	if err := godotenv.Load(); err != nil {
		log.Fatal("fail: .env file could not be loaded")
	}
	// DBへの接続
	db := dao.InitDB()

	// SIGTERM / SIGINTを受け取ったときにDBを閉じる
	closeDBWithSysCall(db)

	// DAOを生成
	userDAO := dao.NewUserDAO(db)

	// Usecaseを生成
	userSearchUsecase := usecase.NewUserSearchUsecase(userDAO)
	userRegisterUsecase := usecase.NewUserRegisterUsecase(userDAO)

	// Controllerを生成
	userSearchController := controller.NewUserSearchController(userSearchUsecase)
	userRegisterController := controller.NewUserRegisterController(userRegisterUsecase)

	// URLとControllerを紐付ける
	http.HandleFunc("/user", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			userSearchController.Handle(w, r)
			return
		}

		if r.Method == http.MethodPost {
			userRegisterController.Handle(w, r)
			return
		}

		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
	})

	log.Println("Listening...")

	if err := http.ListenAndServe(":8080", nil); err != nil {
		log.Fatal(err)
	}
}

// Ctrl+CでHTTPサーバー停止時にDBをクローズする
func closeDBWithSysCall(db *sql.DB) {
	sig := make(chan os.Signal, 1)

	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)

	go func() {
		s := <-sig
		log.Printf("received syscall, %v\n", s)

		if err := db.Close(); err != nil {
			log.Printf("fail: db.Close(), %v\n", err)
			os.Exit(1)
		}

		log.Println("success: db.Close()")
		os.Exit(0)
	}()
}
