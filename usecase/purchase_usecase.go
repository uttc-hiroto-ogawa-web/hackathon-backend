package usecase

import (
	"errors"
	"time"

	"flea-market-app/backend/dao"
	"flea-market-app/backend/model"

	"gorm.io/gorm"
)

var (
	ErrCannotBuyOwnProduct = errors.New("cannot purchase your own product")
	ErrAlreadyPurchased    = errors.New("product has already been purchased")
)

type PurchaseUsecase interface {
	// PurchaseProduct は決済API連携なしの購入確定フロー。
	// 商品の在庫状態(on_sale)チェック→購入レコード作成→商品ステータス更新をトランザクションで行う。
	PurchaseProduct(buyerID, productID uint, shippingAddress string) (*model.Purchase, error)
	ListPurchaseHistory(buyerID uint, page, limit int) ([]model.Purchase, int64, error)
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
	var purchase *model.Purchase

	// 在庫チェックと更新を1トランザクションにまとめ、二重購入(競合)を防ぐ。
	err := u.db.Transaction(func(tx *gorm.DB) error {
		var product model.Product
		// SELECT ... FOR UPDATE 相当の行ロックをかけて競合購入を防止する。
		if err := tx.Set("gorm:query_option", "FOR UPDATE").First(&product, productID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrProductNotFound
			}
			return err
		}

		if product.SellerID == buyerID {
			return ErrCannotBuyOwnProduct
		}
		if product.Status != model.StatusOnSale {
			return ErrAlreadyPurchased
		}

		product.Status = model.StatusSold
		if err := tx.Save(&product).Error; err != nil {
			return err
		}

		newPurchase := &model.Purchase{
			ProductID:       product.ID,
			BuyerID:         buyerID,
			Status:          model.PurchaseCompleted,
			ShippingAddress: shippingAddress,
			PurchasedAt:     time.Now(),
		}
		if err := tx.Create(newPurchase).Error; err != nil {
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

func (u *purchaseUsecase) ListPurchaseHistory(buyerID uint, page, limit int) ([]model.Purchase, int64, error) {
	return u.purchaseDAO.ListByBuyer(buyerID, page, limit)
}
