package controller

import (
	"encoding/json"
	"net/http"

	"hackathon-backend/model"
	"hackathon-backend/usecase"
)

type UserRegisterController struct {
	usecase *usecase.UserRegisterUsecase
}

//controllerを生成
func NewUserRegisterController(
	usecase *usecase.UserRegisterUsecase,
) *UserRegisterController {
	return &UserRegisterController{
		usecase: usecase,
	}
}

func (c *UserRegisterController) Handle(
	w http.ResponseWriter,
	r *http.Request,
) {
	var user model.User

	if err := json.NewDecoder(r.Body).Decode(&user); err != nil {
		http.Error(
			w,
			"invalid request body",
			http.StatusBadRequest,
		)
		return
	}

	if user.Name == "" {
		http.Error(
			w,
			"name is required",
			http.StatusBadRequest,
		)
		return
	}

	if user.Age < 0 {
		http.Error(
			w,
			"age must be 0 or greater",
			http.StatusBadRequest,
		)
		return
	}

	if err := c.usecase.Register(&user); err != nil {
		http.Error(
			w,
			"failed to register user",
			http.StatusInternalServerError,
		)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)

	if err := json.NewEncoder(w).Encode(user); err != nil {
		http.Error(
			w,
			"failed to encode response",
			http.StatusInternalServerError,
		)
	}
}