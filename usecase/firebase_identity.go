package usecase

import (
	"context"

	firebaseauth "firebase.google.com/go/v4/auth"
)

// firebaseIdentity は IdentityProvider のFirebase Authentication版。
type firebaseIdentity struct{ client *firebaseauth.Client }

func NewFirebaseIdentity(client *firebaseauth.Client) IdentityProvider {
	return &firebaseIdentity{client: client}
}

func (f *firebaseIdentity) SetDisabled(ctx context.Context, uid string, disabled bool) error {
	if _, err := f.client.UpdateUser(ctx, uid, (&firebaseauth.UserToUpdate{}).Disabled(disabled)); err != nil {
		return err
	}
	if disabled {
		// 発行済みのログイン(更新トークン)を失効させる。IDトークンは最長1時間有効だが、APIはDBの状態も見て拒否する
		return f.client.RevokeRefreshTokens(ctx, uid)
	}
	return nil
}

func (f *firebaseIdentity) HasPassword(ctx context.Context, uid string) (bool, error) {
	record, err := f.client.GetUser(ctx, uid)
	if err != nil {
		return false, err
	}
	for _, info := range record.ProviderUserInfo {
		if info.ProviderID == "password" {
			return true, nil
		}
	}
	return false, nil
}

func (f *firebaseIdentity) PasswordResetLink(ctx context.Context, email string) (string, error) {
	return f.client.PasswordResetLink(ctx, email)
}
