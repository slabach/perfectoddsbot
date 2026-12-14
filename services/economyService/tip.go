package economyService

import (
	"errors"
	"math"
	"perfectOddsBot/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const MinTipAmount = 1.0

var (
	ErrTipSelf         = errors.New("you cannot tip yourself")
	ErrTipBot          = errors.New("you cannot tip bots")
	ErrTipMinAmount    = errors.New("tip amount must be at least 1")
	ErrTipInsufficient = errors.New("insufficient balance for this tip")
)

type TipResult struct {
	FromBalance float64 `json:"fromBalance"`
	ToBalance   float64 `json:"toBalance"`
	Amount      float64 `json:"amount"`
}

func getOrInitLockedUser(tx *gorm.DB, guild *models.Guild, discordID, username string) (*models.User, error) {
	var u models.User
	res := tx.FirstOrCreate(&u, models.User{DiscordID: discordID, GuildID: guild.GuildID})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 1 {
		u.Points = guild.StartingPoints
		if username != "" {
			u.Username = &username
		}
		if err := tx.Save(&u).Error; err != nil {
			return nil, err
		}
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&u, u.ID).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

// lockTwoUsers locks both users in deterministic lexicographical order inside tx to prevent deadlocks.
func lockTwoUsers(tx *gorm.DB, guild *models.Guild, idA, nameA, idB, nameB string) (*models.User, *models.User, error) {
	if idA < idB {
		a, err := getOrInitLockedUser(tx, guild, idA, nameA)
		if err != nil {
			return nil, nil, err
		}
		b, err := getOrInitLockedUser(tx, guild, idB, nameB)
		if err != nil {
			return nil, nil, err
		}
		return a, b, nil
	}
	b, err := getOrInitLockedUser(tx, guild, idB, nameB)
	if err != nil {
		return nil, nil, err
	}
	a, err := getOrInitLockedUser(tx, guild, idA, nameA)
	if err != nil {
		return nil, nil, err
	}
	return a, b, nil
}

// TransferPoints performs an atomic, 0%-tax peer-to-peer transfer between two guild members.
func TransferPoints(
	db *gorm.DB,
	guild *models.Guild,
	fromID, fromName string,
	toID, toName string,
	toIsBot bool,
	amount float64,
) (*TipResult, error) {
	if db == nil || guild == nil {
		return nil, errors.New("db and guild are required")
	}
	if toIsBot {
		return nil, ErrTipBot
	}
	if fromID == "" || toID == "" {
		return nil, errors.New("both sender and recipient are required")
	}
	if fromID == toID {
		return nil, ErrTipSelf
	}
	if math.IsNaN(amount) || math.IsInf(amount, 0) || amount < MinTipAmount {
		return nil, ErrTipMinAmount
	}
	amount = math.Floor(amount)

	var out TipResult
	err := db.Transaction(func(tx *gorm.DB) error {
		sender, recipient, err := lockTwoUsers(tx, guild, fromID, fromName, toID, toName)
		if err != nil {
			return err
		}
		if sender.Points < amount {
			return ErrTipInsufficient
		}
		sender.Points -= amount
		recipient.Points += amount
		if fromName != "" {
			sender.Username = &fromName
		}
		if toName != "" {
			recipient.Username = &toName
		}
		if err := tx.Save(sender).Error; err != nil {
			return err
		}
		if err := tx.Save(recipient).Error; err != nil {
			return err
		}
		out = TipResult{
			FromBalance: sender.Points,
			ToBalance:   recipient.Points,
			Amount:      amount,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	RecordQuestEvent(db, guild.GuildID, fromID, models.QuestEventTipSent, 1)
	if pts := int(math.Round(amount)); pts >= 1 {
		RecordQuestEvent(db, guild.GuildID, fromID, models.QuestEventTipPoints, pts)
	}
	return &out, nil
}
