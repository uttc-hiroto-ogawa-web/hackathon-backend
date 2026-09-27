package controller

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"hackathon-backend/usecase"
)

type UserSearchController struct {
	usecase *usecase.UserSearchUsecase
}

//controllerを生成
func NewUserSearchController(
	usecase *usecase.UserSearchUsecase,
) *UserSearchController {
	return &UserSearchController{
		usecase: usecase,
	}
}

func (c *UserSearchController) Handle(
	w http.ResponseWriter,
	r *http.Request,
) {
	name := r.URL.Query().Get("name")

	if name == "" {
		http.Error(
			w,
			"name is required",
			http.StatusBadRequest,
		)
		return
	}

	user, err := c.usecase.Search(name)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(
				w,
				"user not found",
				http.StatusNotFound,
			)
			return
		}

		http.Error(
			w,
			"internal server error",
			http.StatusInternalServerError,
		)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	if err := json.NewEncoder(w).Encode(user); err != nil {
		http.Error(
			w,
			"failed to encode response",
			http.StatusInternalServerError,
		)
	}
}