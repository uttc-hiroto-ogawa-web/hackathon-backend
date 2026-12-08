package usecase

import (
	"errors"
	"strings"
	"time"

	"hackathon-backend/dao"
	"hackathon-backend/model"
	"hackathon-backend/secure"
	"hackathon-backend/util"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type PurchaseUsecase interface {
	// PurchaseProduct は決済API連携なしの購入確定フロー。
	// 商品の在庫状態(on_sale)チェック→購入レコード作成→商品ステータス更新をトランザクションで行う。
	PurchaseProduct(buyerID, productID uint, shippingAddress string) (*model.Purchase, error)
	ListPurchaseHistory(buyerID uint, search model.ProductSearch, page, limit int) ([]model.Purchase, int64, error)
}

type purchaseUsecase struct {
	db          *gorm.DB
	productDAO  dao.ProductDAO
	purchaseDAO dao.PurchaseDAO
}

func NewPurchaseUsecase(db *gorm.DB, productDAO dao.ProductDAO, purchaseDAO dao.PurchaseDAO) PurchaseUsecase {
	return &purchaseUsecase{db: db, productDAO: productDAO, purchaseDAO: purchaseDAO}
}

func (u *purchaseUsecase) PurchaseProduct(buyerID, productID uint, shippingAddress string) (*model.Purchase, error) {
	shippingAddress = strings.TrimSpace(shippingAddress)
	if !util.IsValidAddress(shippingAddress) {
		return nil, invalid("shipping_address", "配送先住所は半角英数字・ひらがな・カタカナ・漢字と + - * @ のみ、1〜50文字で入力してください。")
	}

	var purchase *model.Purchase

	// 在庫チェックと更新を1トランザクションにまとめ、二重購入(競合)を防ぐ。
	err := u.db.Transaction(func(tx *gorm.DB) error {
		var product model.Product
		// SELECT ... FOR UPDATE で行ロックをかけ、同時購入を直列化する(GORM v2の書き方)。
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&product, productID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrProductNotFound
			}
			return err
		}

		if product.SellerID == buyerID {
			return ErrCannotBuyOwnProduct
		}
		// 購入済み(sold)と、それ以外の購入不可(審査で非公開など)を区別して返す。
		// ロック取得後の状態で判定するため、同時に2人が購入しても成功するのは1人だけ。
		if product.Status == model.StatusSold {
			return ErrAlreadyPurchased
		}
		if product.IsFlagged || product.Status != model.StatusOnSale {
			return ErrProductNotOnSale
		}

		if err := tx.Model(&model.Product{}).Where("id = ?", product.ID).
			Update("status", model.StatusSold).Error; err != nil {
			return err
		}

		newPurchase := &model.Purchase{
			ProductID:       product.ID,
			BuyerID:         buyerID,
			Status:          model.PurchaseCompleted,
			ShippingAddress: secure.Text(shippingAddress), // 配送先住所は暗号化して保存される
			PurchasedAt:     time.Now(),
		}
		if err := tx.Omit("Product", "Buyer").Create(newPurchase).Error; err != nil {
			return err
		}

		purchase = newPurchase
		return nil
	})

	if err != nil {
		return nil, err
	}
	return purchase, nil
}

func (u *purchaseUsecase) ListPurchaseHistory(buyerID uint, search model.ProductSearch, page, limit int) ([]model.Purchase, int64, error) {
	return u.purchaseDAO.ListByBuyer(buyerID, search, page, limit)
}
