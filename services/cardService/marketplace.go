package cardService

import (
	"errors"
	"fmt"
	"math"
	"perfectOddsBot/models"
	"perfectOddsBot/services/cardService/cards"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	CardMarketFeeRate            = 0.05
	CardMarketListingTTL         = 7 * 24 * time.Hour
	CardMarketMaxListingsPerUser = 10
)

type TradableCardDTO struct {
	InventoryID uint   `json:"inventoryId"`
	CardID      uint   `json:"cardId"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description"`
	FlavorText  string `json:"flavorText"`
	Rarity      string `json:"rarity"`
	RarityColor string `json:"rarityColor"`
	RarityIcon  string `json:"rarityIcon"`
	Expansion   string `json:"expansion"`
}

type CardMarketListingDTO struct {
	ID              uint      `json:"id"`
	GuildID         string    `json:"guildId"`
	SellerDiscordID string    `json:"sellerDiscordId"`
	SellerUsername  string    `json:"sellerUsername"`
	CardID          uint      `json:"cardId"`
	CardCode        string    `json:"cardCode"`
	CardName        string    `json:"cardName"`
	Description     string    `json:"description"`
	FlavorText      string    `json:"flavorText"`
	Rarity          string    `json:"rarity"`
	RarityColor     string    `json:"rarityColor"`
	RarityIcon      string    `json:"rarityIcon"`
	Expansion       string    `json:"expansion"`
	Price           float64   `json:"price"`
	PoolFee         float64   `json:"poolFee"`
	SellerNet       float64   `json:"sellerNet"`
	IsMine          bool      `json:"isMine"`
	ExpiresAt       time.Time `json:"expiresAt"`
	CreatedAt       time.Time `json:"createdAt"`
}

type MarketplacePayload struct {
	Listings        []CardMarketListingDTO `json:"listings"`
	MyTradableCards []TradableCardDTO      `json:"myTradableCards"`
	FeeRate         float64                `json:"feeRate"`
	Pool            float64                `json:"pool"`
}

// IsInventoryCardTradable restricts marketplace listings to clean, unplayed positive cards (excluding curses & attached/timed effects).
func IsInventoryCardTradable(inv models.UserInventory, card *models.Card) (bool, string) {
	if card == nil {
		return false, "card definition could not be found"
	}
	if !card.IsPositive {
		return false, "curses and negative cards cannot be listed on the marketplace"
	}
	if inv.TargetBetID != nil || inv.TargetEntryID != nil || inv.TargetParlayID != nil || inv.TargetUserID != nil || inv.TimesApplied > 0 {
		return false, "active or attached cards cannot be traded"
	}
	if inv.CardID == cards.ShoppingSpreeCardID || inv.BetAmount != 0 {
		return false, "active or timed cards cannot be listed on the marketplace"
	}
	if inv.ExpiresAt != nil {
		return false, "timed cards cannot be listed on the marketplace"
	}
	return true, ""
}

func resolveCardMetaForMarket(db *gorm.DB, cardID uint) (name, desc, flavor, rarity, expansion, colorHex, icon string) {
	if reg := GetCardByID(cardID); reg != nil {
		name = reg.Name
		desc = reg.Description
		flavor = reg.FlavorText
		rarity = reg.Rarity
		if reg.CardRarity.ID != 0 && reg.CardRarity.Name != "" {
			rarity = reg.CardRarity.Name
		}
		expansion = reg.Expansion
	} else if db != nil {
		var c models.Card
		if err := db.Preload("CardRarity").First(&c, cardID).Error; err == nil {
			name = c.Name
			desc = c.Description
			flavor = c.FlavorText
			rarity = c.Rarity
			if c.CardRarity.ID != 0 && c.CardRarity.Name != "" {
				rarity = c.CardRarity.Name
			}
			expansion = c.Expansion
		}
	}
	if rarity == "" {
		rarity = "Common"
	}
	colorHex, icon = DefaultRarityMeta(rarity)
	return name, desc, flavor, rarity, expansion, colorHex, icon
}

func listingToDTO(row models.CardMarketListing, viewerDiscordID string) CardMarketListingDTO {
	rarity := row.Rarity
	if rarity == "" {
		rarity = "Common"
	}
	colorHex, icon := DefaultRarityMeta(rarity)
	fee := math.Round(row.Price*CardMarketFeeRate*10) / 10
	net := math.Round((row.Price-fee)*10) / 10
	return CardMarketListingDTO{
		ID:              row.ID,
		GuildID:         row.GuildID,
		SellerDiscordID: row.SellerDiscordID,
		SellerUsername:  row.SellerUsername,
		CardID:          row.CardID,
		CardCode:        row.CardCode,
		CardName:        row.CardName,
		Description:     row.Description,
		FlavorText:      row.FlavorText,
		Rarity:          rarity,
		RarityColor:     colorHex,
		RarityIcon:      icon,
		Expansion:       row.Expansion,
		Price:           row.Price,
		PoolFee:         fee,
		SellerNet:       net,
		IsMine:          row.SellerDiscordID == viewerDiscordID,
		ExpiresAt:       row.ExpiresAt,
		CreatedAt:       row.CreatedAt,
	}
}

func ListMarketplace(db *gorm.DB, guild *models.Guild, viewerDiscordID string) (*MarketplacePayload, error) {
	if db == nil || guild == nil {
		return nil, errors.New("db and guild are required")
	}
	now := time.Now().UTC()

	var rows []models.CardMarketListing
	if err := db.Where("guild_id = ? AND status = ? AND expires_at > ?",
		guild.GuildID, models.CardMarketStatusActive, now).
		Order("created_at DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}

	listings := make([]CardMarketListingDTO, 0, len(rows))
	for _, r := range rows {
		listings = append(listings, listingToDTO(r, viewerDiscordID))
	}

	tradable := make([]TradableCardDTO, 0)
	if strings.TrimSpace(viewerDiscordID) != "" {
		var u models.User
		if err := db.Where("guild_id = ? AND discord_id = ?", guild.GuildID, viewerDiscordID).First(&u).Error; err == nil && u.ID > 0 {
			var invRows []models.UserInventory
			if err := db.Where("user_id = ? AND guild_id = ? AND deleted_at IS NULL", u.ID, guild.GuildID).Find(&invRows).Error; err == nil {
				for _, inv := range invRows {
					card := GetCardByID(inv.CardID)
					ok, _ := IsInventoryCardTradable(inv, card)
					if !ok {
						continue
					}
					name, desc, flavor, rarity, expansion, colorHex, icon := resolveCardMetaForMarket(db, inv.CardID)
					tradable = append(tradable, TradableCardDTO{
						InventoryID: inv.ID,
						CardID:      inv.CardID,
						Code:        inv.CardCode,
						Name:        name,
						Description: desc,
						FlavorText:  flavor,
						Rarity:      rarity,
						RarityColor: colorHex,
						RarityIcon:  icon,
						Expansion:   expansion,
					})
				}
			}
		}
	}

	return &MarketplacePayload{
		Listings:        listings,
		MyTradableCards: tradable,
		FeeRate:         CardMarketFeeRate,
		Pool:            math.Round(guild.Pool*10) / 10,
	}, nil
}

func CreateMarketListing(
	db *gorm.DB,
	guild *models.Guild,
	sellerDiscordID, sellerUsername string,
	inventoryID uint,
	price float64,
) (*CardMarketListingDTO, error) {
	if db == nil || guild == nil || strings.TrimSpace(sellerDiscordID) == "" || inventoryID == 0 {
		return nil, errors.New("invalid marketplace listing request")
	}
	price = math.Round(price*10) / 10
	if price < 1 || price > 1000000 {
		return nil, errors.New("listing price must be between 1 and 1,000,000")
	}

	now := time.Now().UTC()
	var created models.CardMarketListing

	err := db.Transaction(func(tx *gorm.DB) error {
		var seller models.User
		if err := tx.Where("guild_id = ? AND discord_id = ?", guild.GuildID, sellerDiscordID).First(&seller).Error; err != nil {
			return errors.New("user account not found in this server")
		}

		var inv models.UserInventory
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND user_id = ? AND guild_id = ? AND deleted_at IS NULL", inventoryID, seller.ID, guild.GuildID).
			First(&inv).Error; err != nil {
			return errors.New("card not found in your inventory")
		}

		card := GetCardByID(inv.CardID)
		if ok, reason := IsInventoryCardTradable(inv, card); !ok {
			return errors.New(reason)
		}

		var activeCount int64
		if err := tx.Model(&models.CardMarketListing{}).
			Where("guild_id = ? AND seller_discord_id = ? AND status = ? AND expires_at > ?",
				guild.GuildID, sellerDiscordID, models.CardMarketStatusActive, now).
			Count(&activeCount).Error; err != nil {
			return err
		}
		if activeCount >= CardMarketMaxListingsPerUser {
			return errors.New("you already have the maximum number of active marketplace listings")
		}

		name, desc, flavor, rarity, expansion, _, _ := resolveCardMetaForMarket(tx, inv.CardID)
		if name == "" {
			name = inv.CardCode
		}
		uname := strings.TrimSpace(sellerUsername)
		if uname == "" && seller.Username != nil {
			uname = *seller.Username
		}
		if uname == "" {
			uname = sellerDiscordID
		}

		// Escrow the inventory card by hard-deleting the inventory row until sold/cancelled/expired
		if err := tx.Unscoped().Delete(&inv).Error; err != nil {
			return err
		}

		created = models.CardMarketListing{
			GuildID:         guild.GuildID,
			SellerUserID:    seller.ID,
			SellerDiscordID: sellerDiscordID,
			SellerUsername:  uname,
			CardID:          inv.CardID,
			CardCode:        inv.CardCode,
			CardName:        name,
			Description:     desc,
			FlavorText:      flavor,
			Rarity:          rarity,
			Expansion:       expansion,
			Price:           price,
			Status:          models.CardMarketStatusActive,
			ExpiresAt:       now.Add(CardMarketListingTTL),
		}
		return tx.Create(&created).Error
	})
	if err != nil {
		return nil, err
	}

	dto := listingToDTO(created, sellerDiscordID)
	return &dto, nil
}

func BuyMarketListing(
	db *gorm.DB,
	guild *models.Guild,
	buyerDiscordID, buyerUsername string,
	listingID uint,
) (*CardMarketListingDTO, float64, error) {
	if db == nil || guild == nil || strings.TrimSpace(buyerDiscordID) == "" || listingID == 0 {
		return nil, 0, errors.New("invalid marketplace purchase request")
	}

	now := time.Now().UTC()
	var updated models.CardMarketListing
	var newBalance float64

	err := db.Transaction(func(tx *gorm.DB) error {
		var listing models.CardMarketListing
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND guild_id = ?", listingID, guild.GuildID).
			First(&listing).Error; err != nil {
			return errors.New("listing not found")
		}
		if listing.Status != models.CardMarketStatusActive || !listing.ExpiresAt.After(now) {
			return errors.New("this listing is no longer active")
		}
		if listing.SellerDiscordID == buyerDiscordID {
			return errors.New("you cannot buy your own listing")
		}

		var buyer models.User
		res := tx.Where(models.User{DiscordID: buyerDiscordID, GuildID: guild.GuildID}).
			Attrs(models.User{Points: guild.StartingPoints}).
			FirstOrCreate(&buyer)
		if res.Error != nil {
			return res.Error
		}
		if shoed, sErr := cards.ConcreteShoesActive(tx, buyer.ID, guild.GuildID); sErr != nil {
			return sErr
		} else if shoed {
			return fmt.Errorf("%w (including the Card Marketplace)", ErrConcreteShoesBlocked)
		}
		var seller models.User
		if buyer.ID < listing.SellerUserID {
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&buyer, buyer.ID).Error; err != nil {
				return err
			}
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&seller, listing.SellerUserID).Error; err != nil {
				return errors.New("seller account not found")
			}
		} else {
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&seller, listing.SellerUserID).Error; err != nil {
				return errors.New("seller account not found")
			}
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&buyer, buyer.ID).Error; err != nil {
				return err
			}
		}
		if buyer.Points < listing.Price {
			return errors.New("insufficient points for this purchase")
		}

		var lockedGuild models.Guild
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&lockedGuild, guild.ID).Error; err != nil {
			return err
		}

		poolFee := math.Round(listing.Price*CardMarketFeeRate*10) / 10
		sellerNet := math.Round((listing.Price-poolFee)*10) / 10

		buyer.Points -= listing.Price
		if strings.TrimSpace(buyerUsername) != "" {
			u := strings.TrimSpace(buyerUsername)
			buyer.Username = &u
		}
		seller.Points += sellerNet
		lockedGuild.Pool += poolFee

		if err := tx.Save(&buyer).Error; err != nil {
			return err
		}
		if err := tx.Save(&seller).Error; err != nil {
			return err
		}
		if err := tx.Save(&lockedGuild).Error; err != nil {
			return err
		}

		if err := addCardToInventory(tx, buyer.ID, guild.GuildID, listing.CardID, listing.CardCode, nil); err != nil {
			return err
		}

		bID := buyerDiscordID
		bName := strings.TrimSpace(buyerUsername)
		listing.Status = models.CardMarketStatusSold
		listing.BuyerDiscordID = &bID
		if bName != "" {
			listing.BuyerUsername = &bName
		}
		listing.PoolFee = poolFee
		listing.SellerNet = sellerNet
		listing.SoldAt = &now
		if err := tx.Save(&listing).Error; err != nil {
			return err
		}

		updated = listing
		newBalance = math.Round(buyer.Points*10) / 10
		return nil
	})
	if err != nil {
		return nil, 0, err
	}

	dto := listingToDTO(updated, buyerDiscordID)
	return &dto, newBalance, nil
}

func CancelMarketListing(
	db *gorm.DB,
	guild *models.Guild,
	actorDiscordID string,
	isAdmin bool,
	listingID uint,
) error {
	if db == nil || guild == nil || strings.TrimSpace(actorDiscordID) == "" || listingID == 0 {
		return errors.New("invalid marketplace cancel request")
	}

	return db.Transaction(func(tx *gorm.DB) error {
		var listing models.CardMarketListing
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND guild_id = ?", listingID, guild.GuildID).
			First(&listing).Error; err != nil {
			return errors.New("listing not found")
		}
		if listing.Status != models.CardMarketStatusActive {
			return errors.New("only active listings can be cancelled")
		}
		if listing.SellerDiscordID != actorDiscordID && !isAdmin {
			return errors.New("you can only cancel your own listings")
		}

		if err := addCardToInventory(tx, listing.SellerUserID, listing.GuildID, listing.CardID, listing.CardCode, nil); err != nil {
			return err
		}
		return tx.Model(&listing).Update("status", models.CardMarketStatusCancelled).Error
	})
}

// ExpireStaleMarketListings returns expired escrowed cards back to sellers.
func ExpireStaleMarketListings(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	now := time.Now().UTC()
	var dueIDs []uint
	if err := db.Model(&models.CardMarketListing{}).
		Where("status = ? AND expires_at <= ?", models.CardMarketStatusActive, now).
		Pluck("id", &dueIDs).Error; err != nil {
		return err
	}
	for _, id := range dueIDs {
		_ = db.Transaction(func(tx *gorm.DB) error {
			var listing models.CardMarketListing
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&listing, id).Error; err != nil {
				return err
			}
			if listing.Status != models.CardMarketStatusActive || listing.ExpiresAt.After(now) {
				return nil
			}
			if err := addCardToInventory(tx, listing.SellerUserID, listing.GuildID, listing.CardID, listing.CardCode, nil); err != nil {
				return err
			}
			return tx.Model(&listing).Update("status", models.CardMarketStatusExpired).Error
		})
	}
	return nil
}
