package usecase

import (
	"hackathon-backend/model"
	"testing"
)

func TestValidateUser(t *testing.T) {
	tests := []struct {
		name    string
		age     int
		wantErr bool
	}{
		{
			name:    "taro",
			age:     20,
			wantErr: false,
		},
		{
			name:    "太郎",
			age:     20,
			wantErr: false,
		},
		{
			name:    "",
			age:     20,
			wantErr: true,
		},
		{
			name:    "   ",
			age:     20,
			wantErr: true,
		},
		{
			name:    "taro",
			age:     -1,
			wantErr: true,
		},
		{
			name:    "taro",
			age:     151,
			wantErr: true,
		},
		{
			name:    "taro",
			age:     0,
			wantErr: true,
		},
		{
			name:    "taro",
			age:     150,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			user := &model.User{
				Name: tt.name,
				Age:  tt.age,
			}
			err := ValidateUser(user)

			if (err != nil) != tt.wantErr {
				t.Errorf(
					"ValidateUser() error = %v, wantErr = %v",
					err,
					tt.wantErr,
				)
			}
		})
	}
}
