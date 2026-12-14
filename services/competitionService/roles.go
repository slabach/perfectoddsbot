package competitionService

import (
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/i18n"
	"sort"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

type AssignableRoleDTO struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Color      int    `json:"color"`
	Position   int    `json:"position"`
	Assignable bool   `json:"assignable"`
	Reason     string `json:"reason,omitempty"`
}

type GuildRolesInspection struct {
	BotHasManageRoles  bool                `json:"botHasManageRoles"`
	BotHighestPosition int                 `json:"botHighestPosition"`
	BotRoleName        string              `json:"botRoleName,omitempty"`
	SetupInstructions  string              `json:"setupInstructions,omitempty"`
	Roles              []AssignableRoleDTO `json:"roles"`
}

func InspectGuildRoles(s *discordgo.Session, guildID string) (*GuildRolesInspection, error) {
	out := &GuildRolesInspection{
		Roles: []AssignableRoleDTO{},
	}
	if s == nil || strings.TrimSpace(guildID) == "" {
		return out, nil
	}

	guildRoles, err := s.GuildRoles(guildID)
	if err != nil {
		return out, err
	}

	roleByID := make(map[string]*discordgo.Role, len(guildRoles))
	for _, r := range guildRoles {
		if r != nil {
			roleByID[r.ID] = r
		}
	}

	var botID string
	if s.State != nil && s.State.User != nil {
		botID = s.State.User.ID
	}

	var botRoles []string
	if botID != "" {
		if s.State != nil {
			if m, mErr := s.State.Member(guildID, botID); mErr == nil && m != nil {
				botRoles = m.Roles
			}
		}
		if len(botRoles) == 0 {
			if m, mErr := s.GuildMember(guildID, botID); mErr == nil && m != nil {
				botRoles = m.Roles
			}
		}
	}

	botHighestPos := -1
	botHighestName := ""
	botHasManage := false
	for _, rID := range botRoles {
		r := roleByID[rID]
		if r == nil {
			continue
		}
		if r.Permissions&(discordgo.PermissionManageRoles|discordgo.PermissionAdministrator) != 0 {
			botHasManage = true
		}
		if r.Position > botHighestPos {
			botHighestPos = r.Position
			botHighestName = r.Name
		}
	}
	if everyone := roleByID[guildID]; everyone != nil {
		if everyone.Permissions&(discordgo.PermissionManageRoles|discordgo.PermissionAdministrator) != 0 {
			botHasManage = true
		}
	}

	out.BotHasManageRoles = botHasManage
	out.BotHighestPosition = botHighestPos
	out.BotRoleName = botHighestName

	hasUnassignable := false
	for _, r := range guildRoles {
		if r == nil || r.ID == guildID || r.Managed {
			continue
		}
		assignable := true
		reason := ""
		if !botHasManage {
			assignable = false
			reason = "Bot lacks Manage Roles permission"
			hasUnassignable = true
		} else if r.Position >= botHighestPos {
			assignable = false
			reason = "Role is above or equal to the bot's highest role"
			hasUnassignable = true
		}
		out.Roles = append(out.Roles, AssignableRoleDTO{
			ID:         r.ID,
			Name:       r.Name,
			Color:      r.Color,
			Position:   r.Position,
			Assignable: assignable,
			Reason:     reason,
		})
	}

	sort.Slice(out.Roles, func(i, j int) bool {
		if out.Roles[i].Position != out.Roles[j].Position {
			return out.Roles[i].Position > out.Roles[j].Position
		}
		return strings.ToLower(out.Roles[i].Name) < strings.ToLower(out.Roles[j].Name)
	})

	if !botHasManage {
		out.SetupInstructions = "To auto-assign winner roles, open Discord Server Settings → Roles, select the PerfectOddsBot role, enable \"Manage Roles\", and drag it above the prize role."
	} else if hasUnassignable {
		out.SetupInstructions = "Grayed-out roles sit above the bot's highest role. In Discord Server Settings → Roles, drag the PerfectOddsBot role above any role you want to award."
	}

	return out, nil
}

func ValidateWinnerRole(s *discordgo.Session, guildID, roleID string) (string, error) {
	roleID = strings.TrimSpace(roleID)
	if roleID == "" {
		return "", nil
	}
	if s == nil {
		return "", nil
	}
	insp, err := InspectGuildRoles(s, guildID)
	if err != nil {
		return "", fmt.Errorf("failed to inspect server roles: %w", err)
	}
	for _, r := range insp.Roles {
		if r.ID == roleID {
			if !r.Assignable {
				msg := r.Reason
				if insp.SetupInstructions != "" {
					msg += ". " + insp.SetupInstructions
				}
				return r.Name, fmt.Errorf("role @%s cannot be assigned by the bot: %s", r.Name, msg)
			}
			return r.Name, nil
		}
	}
	return "", fmt.Errorf("role not found or cannot be managed (bot/integration roles and @everyone are excluded)")
}

// ApplyWinnerRole removes the prize role from the previous competition winner (when configured)
// and assigns it to all current winner(s). Failures are non-fatal and return a fallback note
// for the server announcement embed (never sending DMs).
func ApplyWinnerRole(
	s *discordgo.Session,
	db *gorm.DB,
	guild *models.Guild,
	comp *models.PointsCompetition,
	winnerIDs []string,
) (assigned bool, fallbackNote string) {
	if comp == nil || comp.WinnerRoleID == nil || strings.TrimSpace(*comp.WinnerRoleID) == "" {
		return false, ""
	}
	roleID := strings.TrimSpace(*comp.WinnerRoleID)
	roleDisplay := comp.WinnerRoleName
	if strings.TrimSpace(roleDisplay) == "" {
		roleDisplay = fmt.Sprintf("<@&%s>", roleID)
	} else {
		roleDisplay = fmt.Sprintf("<@&%s>", roleID)
	}
	locale := i18n.GuildLocale(guild)

	if s == nil || len(winnerIDs) == 0 {
		return false, ""
	}

	winnerSet := make(map[string]bool, len(winnerIDs))
	orderedWinners := make([]string, 0, len(winnerIDs))
	winnerMentions := make([]string, 0, len(winnerIDs))
	for _, id := range winnerIDs {
		id = strings.TrimSpace(id)
		if id == "" || winnerSet[id] {
			continue
		}
		winnerSet[id] = true
		orderedWinners = append(orderedWinners, id)
		winnerMentions = append(winnerMentions, fmt.Sprintf("<@%s>", id))
	}
	if len(winnerSet) == 0 {
		return false, ""
	}

	if comp.RemoveRoleFromPrevWinner && db != nil {
		var prev models.PointsCompetition
		err := db.Where(
			"guild_id = ? AND id <> ? AND is_legacy = ? AND status = ? AND winner_role_id = ?",
			comp.GuildID, comp.ID, false, models.CompetitionStatusCompleted, roleID,
		).Order("completed_at DESC, id DESC").First(&prev).Error
		if err == nil {
			for _, prevID := range prev.WinnerDiscordIDsSlice() {
				if winnerSet[prevID] {
					continue
				}
				_ = s.GuildMemberRoleRemove(comp.GuildID, prevID, roleID)
			}
		}
	}

	var failedMentions []string
	for _, id := range orderedWinners {
		if err := s.GuildMemberRoleAdd(comp.GuildID, id, roleID); err != nil {
			failedMentions = append(failedMentions, fmt.Sprintf("<@%s>", id))
		}
	}

	if len(failedMentions) > 0 {
		return false, i18n.T(locale, "competition.embed.role_fallback_body", map[string]any{
			"role":    roleDisplay,
			"winners": formatCappedMentions(failedMentions, 15),
		})
	}
	return true, i18n.T(locale, "competition.embed.role_awarded", map[string]any{
		"role":    roleDisplay,
		"winners": formatCappedMentions(winnerMentions, 15),
	})
}

func formatCappedMentions(items []string, limit int) string {
	if len(items) <= limit || limit <= 0 {
		return strings.Join(items, ", ")
	}
	return fmt.Sprintf("%s (+%d more)", strings.Join(items[:limit], ", "), len(items)-limit)
}
