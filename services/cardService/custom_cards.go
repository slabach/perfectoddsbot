package cardService

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"math/big"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"strings"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

type CustomCardInput struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	FlavorText  string  `json:"flavorText"`
	Rarity      string  `json:"rarity"`
	EffectType  string  `json:"effectType"`
	EffectValue float64 `json:"effectValue"`
	Weight      int     `json:"weight"`
	Enabled     *bool   `json:"enabled"`
}

func NormalizeCustomCardRarity(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "common":
		return "Common", true
	case "uncommon":
		return "Uncommon", true
	case "rare":
		return "Rare", true
	case "epic":
		return "Epic", true
	case "mythic":
		return "Mythic", true
	default:
		return "", false
	}
}

func NormalizeCustomCardEffectType(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case models.CustomCardEffectGainPoints:
		return models.CustomCardEffectGainPoints, true
	case models.CustomCardEffectLosePointsPool:
		return models.CustomCardEffectLosePointsPool, true
	case models.CustomCardEffectStealRandom:
		return models.CustomCardEffectStealRandom, true
	case models.CustomCardEffectGiftRandom:
		return models.CustomCardEffectGiftRandom, true
	case models.CustomCardEffectPoolSlice:
		return models.CustomCardEffectPoolSlice, true
	case models.CustomCardEffectFlavorOnly:
		return models.CustomCardEffectFlavorOnly, true
	default:
		return "", false
	}
}

func ValidateCustomCardInput(in *CustomCardInput) error {
	if in == nil {
		return errors.New("custom card payload is required")
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.FlavorText = strings.TrimSpace(in.FlavorText)

	nameLen := utf8.RuneCountInString(in.Name)
	if nameLen < 1 || nameLen > 80 {
		return errors.New("card name must be between 1 and 80 characters")
	}
	descLen := utf8.RuneCountInString(in.Description)
	if descLen < 1 || descLen > 280 {
		return errors.New("card description must be between 1 and 280 characters")
	}
	if utf8.RuneCountInString(in.FlavorText) > 220 {
		return errors.New("flavor text must be 220 characters or fewer")
	}

	rarity, ok := NormalizeCustomCardRarity(in.Rarity)
	if !ok {
		return errors.New("rarity must be Common, Uncommon, Rare, Epic, or Mythic")
	}
	in.Rarity = rarity

	effType, ok := NormalizeCustomCardEffectType(in.EffectType)
	if !ok {
		return errors.New("invalid custom card effect type")
	}
	in.EffectType = effType

	if in.Weight == 0 {
		in.Weight = 10
	}
	if in.Weight < 1 || in.Weight > 100 {
		return errors.New("weight must be between 1 and 100")
	}

	switch effType {
	case models.CustomCardEffectFlavorOnly:
		in.EffectValue = 0
	case models.CustomCardEffectPoolSlice:
		v := math.Round(in.EffectValue*10) / 10
		if v < 5 || v > 25 {
			return errors.New("pool slice percentage must be between 5% and 25%")
		}
		in.EffectValue = v
	case models.CustomCardEffectGainPoints,
		models.CustomCardEffectLosePointsPool,
		models.CustomCardEffectStealRandom,
		models.CustomCardEffectGiftRandom:
		v := math.Round(in.EffectValue*10) / 10
		if v < 1 || v > 5000 {
			return errors.New("point amount must be between 1 and 5000")
		}
		in.EffectValue = v
	}
	return nil
}

func ListGuildCustomCards(db *gorm.DB, guildID string, onlyEnabled bool) ([]models.GuildCustomCard, error) {
	if db == nil || strings.TrimSpace(guildID) == "" {
		return []models.GuildCustomCard{}, nil
	}
	q := db.Where("guild_id = ?", guildID)
	if onlyEnabled {
		q = q.Where("enabled = ?", true)
	}
	var out []models.GuildCustomCard
	if err := q.Order("id ASC").Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func CreateGuildCustomCard(db *gorm.DB, guild *models.Guild, in CustomCardInput, creatorDiscordID string) (*models.GuildCustomCard, error) {
	if db == nil || guild == nil {
		return nil, errors.New("db and guild are required")
	}
	if !guild.HasPremiumAccess() {
		return nil, errors.New("Custom Server Cards require PerfectOdds Pro (or an active 14-day trial)")
	}
	if err := ValidateCustomCardInput(&in); err != nil {
		return nil, err
	}
	var count int64
	if err := db.Model(&models.GuildCustomCard{}).Where("guild_id = ?", guild.GuildID).Count(&count).Error; err != nil {
		return nil, err
	}
	if count >= models.MaxCustomCardsPerGuild {
		return nil, fmt.Errorf("custom card limit reached (%d per server)", models.MaxCustomCardsPerGuild)
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	row := &models.GuildCustomCard{
		GuildID:            guild.GuildID,
		Name:               in.Name,
		Description:        in.Description,
		FlavorText:         in.FlavorText,
		Rarity:             in.Rarity,
		EffectType:         in.EffectType,
		EffectValue:        in.EffectValue,
		Weight:             in.Weight,
		Enabled:            enabled,
		CreatedByDiscordID: strings.TrimSpace(creatorDiscordID),
	}
	if err := db.Create(row).Error; err != nil {
		return nil, err
	}
	return row, nil
}

func UpdateGuildCustomCard(db *gorm.DB, guild *models.Guild, cardID uint, in CustomCardInput) (*models.GuildCustomCard, error) {
	if db == nil || guild == nil || cardID == 0 {
		return nil, errors.New("invalid custom card update request")
	}
	if !guild.HasPremiumAccess() {
		return nil, errors.New("Custom Server Cards require PerfectOdds Pro (or an active 14-day trial)")
	}
	if err := ValidateCustomCardInput(&in); err != nil {
		return nil, err
	}
	var row models.GuildCustomCard
	if err := db.Where("id = ? AND guild_id = ?", cardID, guild.GuildID).First(&row).Error; err != nil {
		return nil, errors.New("custom card not found")
	}
	row.Name = in.Name
	row.Description = in.Description
	row.FlavorText = in.FlavorText
	row.Rarity = in.Rarity
	row.EffectType = in.EffectType
	row.EffectValue = in.EffectValue
	row.Weight = in.Weight
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}
	if err := db.Save(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func DeleteGuildCustomCard(db *gorm.DB, guildID string, cardID uint) error {
	if db == nil || strings.TrimSpace(guildID) == "" || cardID == 0 {
		return errors.New("invalid custom card delete request")
	}
	res := db.Where("id = ? AND guild_id = ?", cardID, guildID).Delete(&models.GuildCustomCard{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("custom card not found")
	}
	return nil
}

func rarityTemplateForName(rarityName string) models.CardRarity {
	deckMu.RLock()
	for i := range Deck {
		if strings.EqualFold(Deck[i].CardRarity.Name, rarityName) && Deck[i].CardRarity.ID != 0 {
			r := Deck[i].CardRarity
			deckMu.RUnlock()
			return r
		}
	}
	deckMu.RUnlock()

	weight := 60
	var fallbackID uint = 1
	switch strings.ToLower(strings.TrimSpace(rarityName)) {
	case "uncommon":
		weight = 25
		fallbackID = 2
	case "rare":
		weight = 10
		fallbackID = 3
	case "epic":
		weight = 4
		fallbackID = 4
	case "mythic":
		weight = 1
		fallbackID = 5
	}
	color, icon := DefaultRarityMeta(rarityName)
	return models.CardRarity{
		ID:     fallbackID,
		Name:   rarityName,
		Weight: weight,
		Color:  color,
		Icon:   icon,
	}
}

func pickRandomOtherUserTx(tx *gorm.DB, guildID, excludeDiscordID string, minPoints float64) (*models.User, error) {
	var users []models.User
	q := tx.Where("guild_id = ? AND discord_id <> ?", guildID, excludeDiscordID)
	if minPoints > 0 {
		q = q.Where("points > 0")
	}
	if err := q.Find(&users).Error; err != nil {
		return nil, err
	}
	if len(users) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(len(users))))
	if err != nil {
		return &users[0], nil
	}
	return &users[n.Int64()], nil
}

func buildCustomCardHandler(cc models.GuildCustomCard) models.CardHandler {
	return func(s *discordgo.Session, tx *gorm.DB, userID string, guildID string) (*models.CardResult, error) {
		var guild models.Guild
		if tx != nil {
			_ = tx.Where("guild_id = ?", guildID).First(&guild).Error
		}
		var drawer models.User
		if tx != nil {
			_ = tx.Where("guild_id = ? AND discord_id = ?", guildID, userID).First(&drawer).Error
		}

		res := &models.CardResult{
			Message: cc.Description,
		}

		switch cc.EffectType {
		case models.CustomCardEffectGainPoints:
			res.PointsDelta = cc.EffectValue
			res.Message = fmt.Sprintf("%s (+%s)", cc.Description, common.FormatCurrency(&guild, cc.EffectValue))

		case models.CustomCardEffectLosePointsPool:
			actual := math.Min(drawer.Points, cc.EffectValue)
			if actual < 0 {
				actual = 0
			}
			actual = math.Round(actual*10) / 10
			res.PointsDelta = -actual
			res.PoolDelta = actual
			res.Message = fmt.Sprintf("%s (-%s to Pool)", cc.Description, common.FormatCurrency(&guild, actual))

		case models.CustomCardEffectStealRandom:
			if tx == nil {
				return res, nil
			}
			target, err := pickRandomOtherUserTx(tx, guildID, userID, 1)
			if err != nil {
				res.Message = fmt.Sprintf("%s (No other members with points to steal from!)", cc.Description)
				return res, nil
			}
			actual := math.Min(target.Points, cc.EffectValue)
			actual = math.Round(actual*10) / 10
			if actual <= 0 {
				res.Message = fmt.Sprintf("%s (Nothing to steal!)", cc.Description)
				return res, nil
			}
			targetID := target.DiscordID
			res.PointsDelta = actual
			res.TargetUserID = &targetID
			res.TargetPointsDelta = -actual
			res.Message = fmt.Sprintf("%s (Stole %s from <@%s>!)", cc.Description, common.FormatCurrency(&guild, actual), targetID)

		case models.CustomCardEffectGiftRandom:
			if tx == nil {
				return res, nil
			}
			target, err := pickRandomOtherUserTx(tx, guildID, userID, 0)
			if err != nil {
				res.Message = fmt.Sprintf("%s (No other members found to gift!)", cc.Description)
				return res, nil
			}
			actual := math.Min(drawer.Points, cc.EffectValue)
			actual = math.Round(actual*10) / 10
			if actual <= 0 {
				res.Message = fmt.Sprintf("%s (Insufficient balance to gift.)", cc.Description)
				return res, nil
			}
			targetID := target.DiscordID
			res.PointsDelta = -actual
			res.TargetUserID = &targetID
			res.TargetPointsDelta = actual
			res.Message = fmt.Sprintf("%s (Gifted %s to <@%s>!)", cc.Description, common.FormatCurrency(&guild, actual), targetID)

		case models.CustomCardEffectPoolSlice:
			if guild.Pool <= 0 {
				res.Message = fmt.Sprintf("%s (The Pool was empty!)", cc.Description)
				return res, nil
			}
			payout := math.Round(guild.Pool*(cc.EffectValue/100.0)*10) / 10
			if payout > guild.Pool {
				payout = guild.Pool
			}
			if payout <= 0 {
				payout = 0
			}
			res.PointsDelta = payout
			res.PoolDelta = -payout
			res.Message = fmt.Sprintf("%s (Won %s from the Card Pool!)", cc.Description, common.FormatCurrency(&guild, payout))

		case models.CustomCardEffectFlavorOnly:
			fallthrough
		default:
			res.Message = cc.Description
		}
		return res, nil
	}
}

func customCardToVirtualModel(cc models.GuildCustomCard) *models.Card {
	rarityMeta := rarityTemplateForName(cc.Rarity)
	weight := cc.Weight
	if weight <= 0 {
		weight = 10
	}
	return &models.Card{
		ID:          0,
		Code:        fmt.Sprintf("CUSTOM_%d", cc.ID),
		Name:        cc.Name,
		Description: cc.Description,
		FlavorText:  cc.FlavorText,
		Rarity:      rarityMeta.Name,
		CardRarity:  rarityMeta,
		Weight:      weight,
		Expansion:   "Custom",
		Active:      cc.Enabled,
		HandlerName: "custom:" + cc.EffectType,
		Handler:     buildCustomCardHandler(cc),
	}
}

func customCardsAsDeckModels(db *gorm.DB, guild *models.Guild) []*models.Card {
	if db == nil || guild == nil || !guild.HasPremiumAccess() {
		return nil
	}
	rows, err := ListGuildCustomCards(db, guild.GuildID, true)
	if err != nil || len(rows) == 0 {
		return nil
	}
	out := make([]*models.Card, 0, len(rows))
	for _, r := range rows {
		out = append(out, customCardToVirtualModel(r))
	}
	return out
}
