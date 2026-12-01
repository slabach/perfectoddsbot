package handlers

import (
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/models"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

const (
	contactRateLimitMax    = 5
	contactRateLimitWindow = 15 * time.Minute
	supportEmailAddress    = "admin@perfectfall.com"
)

var validContactCategories = map[string]string{
	"support": "Support",
	"bug":     "Bug Report",
	"feature": "Feature Request",
	"billing": "Premium / Billing",
	"privacy": "Privacy / Data",
	"other":   "Other",
}

func normalizeContactCategory(raw string) string {
	key := strings.ToLower(strings.TrimSpace(raw))
	if _, ok := validContactCategories[key]; ok {
		return key
	}
	return "support"
}

func isPlausibleEmail(email string) bool {
	trimmed := strings.TrimSpace(email)
	if trimmed == "" || len(trimmed) > 255 || strings.ContainsAny(trimmed, " \t\r\n") {
		return false
	}
	at := strings.IndexByte(trimmed, '@')
	if at <= 0 || at != strings.LastIndexByte(trimmed, '@') {
		return false
	}
	domain := trimmed[at+1:]
	dot := strings.LastIndexByte(domain, '.')
	return dot > 0 && dot < len(domain)-1
}

func extractClientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		first := strings.TrimSpace(strings.Split(xff, ",")[0])
		if first != "" {
			return first
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}

func (h *Handler) allowContactSubmission(ip string) bool {
	state := h.ensureBotAdminState()
	now := time.Now()
	cutoff := now.Add(-contactRateLimitWindow)

	state.contactMu.Lock()
	defer state.contactMu.Unlock()

	if state.contactHits == nil {
		state.contactHits = make(map[string][]time.Time)
	}
	prev := state.contactHits[ip]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= contactRateLimitMax {
		state.contactHits[ip] = kept
		return false
	}
	state.contactHits[ip] = append(kept, now)
	return true
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

func (h *Handler) notifyBotAdminsOfContact(msg models.ContactMessage, portalURL string) {
	if h.Session == nil || h.Auth == nil || len(h.Auth.BotAdminIDs) == 0 {
		return
	}

	catLabel := validContactCategories[msg.Category]
	if catLabel == "" {
		catLabel = msg.Category
	}

	senderParts := make([]string, 0, 3)
	if msg.DiscordUsername != "" && msg.DiscordUserID != "" {
		senderParts = append(senderParts, fmt.Sprintf("%s (<@%s>)", msg.DiscordUsername, msg.DiscordUserID))
	}
	if msg.ContactName != "" {
		senderParts = append(senderParts, msg.ContactName)
	}
	if msg.ContactEmail != "" {
		senderParts = append(senderParts, msg.ContactEmail)
	}
	senderStr := strings.Join(senderParts, " • ")
	if senderStr == "" {
		senderStr = "Anonymous visitor"
	}

	fields := []*discordgo.MessageEmbedField{
		{Name: "From", Value: truncateRunes(senderStr, 1024), Inline: false},
		{Name: "Category", Value: catLabel, Inline: true},
		{Name: "Ticket", Value: fmt.Sprintf("#%d", msg.ID), Inline: true},
	}
	if msg.GuildName != "" {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Server",
			Value:  truncateRunes(msg.GuildName, 256),
			Inline: true,
		})
	}

	adminLink := strings.TrimRight(portalURL, "/") + "/admin"
	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("📬 New Contact Message: %s", truncateRunes(msg.Subject, 200)),
		Description: truncateRunes(msg.Message, 1500),
		Fields:      fields,
		Color:       defaultEmbedColor,
		Timestamp:   msg.CreatedAt.UTC().Format(time.RFC3339),
		Footer: &discordgo.MessageEmbedFooter{
			Text: fmt.Sprintf("View & reply in Bot Admin Inbox • %s", adminLink),
		},
	}

	for _, adminID := range h.Auth.BotAdminIDs {
		ch, err := h.Session.UserChannelCreate(adminID)
		if err != nil || ch == nil {
			log.Printf("contact notify: unable to open DM with admin %s: %v", adminID, err)
			continue
		}
		if _, err := h.Session.ChannelMessageSendEmbed(ch.ID, embed); err != nil {
			log.Printf("contact notify: unable to DM admin %s: %v", adminID, err)
		}
	}
}

func (h *Handler) HandleSubmitContact(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Category     string `json:"category"`
		Subject      string `json:"subject"`
		Message      string `json:"message"`
		ContactName  string `json:"contactName"`
		ContactEmail string `json:"contactEmail"`
		GuildID      string `json:"guildId"`
		GuildName    string `json:"guildName"`
		Website      string `json:"website"` // hidden honeypot field
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	// Silently accept honeypot bot submissions without saving or notifying.
	if strings.TrimSpace(body.Website) != "" {
		writeJSON(w, http.StatusCreated, map[string]interface{}{
			"ok": true,
			"id": 0,
		})
		return
	}

	// Optional verified session enrichment (never trust client-supplied Discord IDs).
	var sess *auth.SessionData
	if h.Auth != nil {
		if cookie, err := r.Cookie(auth.SessionCookieName); err == nil && cookie.Value != "" {
			if verified, vErr := h.Auth.VerifySession(cookie.Value); vErr == nil {
				sess = verified
			}
		}
	}

	category := normalizeContactCategory(body.Category)
	subject := strings.TrimSpace(body.Subject)
	message := strings.TrimSpace(body.Message)
	contactName := strings.TrimSpace(body.ContactName)
	contactEmail := strings.TrimSpace(body.ContactEmail)
	guildID := strings.TrimSpace(body.GuildID)
	guildName := strings.TrimSpace(body.GuildName)

	if len([]rune(subject)) < 2 || len([]rune(subject)) > 160 {
		writeError(w, http.StatusBadRequest, "Subject must be between 2 and 160 characters")
		return
	}
	if len([]rune(message)) < 10 || len([]rune(message)) > 3000 {
		writeError(w, http.StatusBadRequest, "Message must be between 10 and 3000 characters")
		return
	}
	if len([]rune(contactName)) > 128 {
		writeError(w, http.StatusBadRequest, "Name cannot exceed 128 characters")
		return
	}
	if contactEmail != "" && !isPlausibleEmail(contactEmail) {
		writeError(w, http.StatusBadRequest, "Please enter a valid email address")
		return
	}
	if sess == nil && contactEmail == "" {
		writeError(w, http.StatusBadRequest, "Email address is required when not signed in with Discord")
		return
	}
	if len([]rune(guildID)) > 64 {
		guildID = string([]rune(guildID)[:64])
	}
	if len([]rune(guildName)) > 128 {
		guildName = string([]rune(guildName)[:128])
	}

	ip := extractClientIP(r)
	if !h.allowContactSubmission(ip) {
		writeError(w, http.StatusTooManyRequests, "Too many contact submissions recently. Please wait a few minutes or email "+supportEmailAddress)
		return
	}

	if h.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}

	record := models.ContactMessage{
		Category:     category,
		Subject:      subject,
		Message:      message,
		ContactName:  contactName,
		ContactEmail: contactEmail,
		GuildID:      guildID,
		GuildName:    guildName,
		Status:       models.ContactStatusNew,
	}
	if sess != nil {
		record.DiscordUserID = sess.UserID
		if strings.TrimSpace(sess.DisplayName) != "" && sess.Username != "" && sess.DisplayName != sess.Username {
			record.DiscordUsername = fmt.Sprintf("%s (@%s)", sess.DisplayName, sess.Username)
		} else if sess.Username != "" {
			record.DiscordUsername = "@" + sess.Username
		} else {
			record.DiscordUsername = sess.DisplayName
		}
	}

	if err := h.DB.Create(&record).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save contact message")
		return
	}

	portalURL := auth.RequestBaseURL(r, h.BaseURL)
	go h.notifyBotAdminsOfContact(record, portalURL)

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"ok": true,
		"id": record.ID,
	})
}

type contactMessageDTO struct {
	ID              uint       `json:"id"`
	Category        string     `json:"category"`
	Subject         string     `json:"subject"`
	Message         string     `json:"message"`
	ContactName     string     `json:"contactName"`
	ContactEmail    string     `json:"contactEmail"`
	DiscordUserID   string     `json:"discordUserId"`
	DiscordUsername string     `json:"discordUsername"`
	GuildID         string     `json:"guildId"`
	GuildName       string     `json:"guildName"`
	Status          string     `json:"status"`
	AdminNotes      string     `json:"adminNotes"`
	LastReplyText   string     `json:"lastReplyText"`
	LastRepliedAt   *time.Time `json:"lastRepliedAt,omitempty"`
	CreatedAt       time.Time  `json:"createdAt"`
}

func toContactDTO(m models.ContactMessage) contactMessageDTO {
	return contactMessageDTO{
		ID:              m.ID,
		Category:        m.Category,
		Subject:         m.Subject,
		Message:         m.Message,
		ContactName:     m.ContactName,
		ContactEmail:    m.ContactEmail,
		DiscordUserID:   m.DiscordUserID,
		DiscordUsername: m.DiscordUsername,
		GuildID:         m.GuildID,
		GuildName:       m.GuildName,
		Status:          m.Status,
		AdminNotes:      m.AdminNotes,
		LastReplyText:   m.LastReplyText,
		LastRepliedAt:   m.LastRepliedAt,
		CreatedAt:       m.CreatedAt,
	}
}

func (h *Handler) HandleBotAdminListContact(w http.ResponseWriter, r *http.Request) {
	if h.DB == nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"messages": []contactMessageDTO{},
			"counts":   map[string]int64{"total": 0, "unread": 0, "open": 0, "resolved": 0},
		})
		return
	}

	statusFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	q := strings.TrimSpace(r.URL.Query().Get("q"))

	var totalCount, unreadCount, resolvedCount int64
	h.DB.Model(&models.ContactMessage{}).Count(&totalCount)
	h.DB.Model(&models.ContactMessage{}).Where("status = ?", models.ContactStatusNew).Count(&unreadCount)
	h.DB.Model(&models.ContactMessage{}).Where("status = ?", models.ContactStatusResolved).Count(&resolvedCount)

	tx := h.DB.Model(&models.ContactMessage{})
	switch statusFilter {
	case "new", "unread":
		tx = tx.Where("status = ?", models.ContactStatusNew)
	case "open":
		tx = tx.Where("status <> ?", models.ContactStatusResolved)
	case "read":
		tx = tx.Where("status = ?", models.ContactStatusRead)
	case "resolved":
		tx = tx.Where("status = ?", models.ContactStatusResolved)
	}
	if q != "" {
		like := "%" + q + "%"
		tx = tx.Where(
			"subject LIKE ? OR message LIKE ? OR contact_name LIKE ? OR contact_email LIKE ? OR discord_username LIKE ? OR guild_name LIKE ?",
			like, like, like, like, like, like,
		)
	}

	var rows []models.ContactMessage
	tx.Order("created_at DESC").Limit(100).Find(&rows)

	out := make([]contactMessageDTO, 0, len(rows))
	for _, m := range rows {
		out = append(out, toContactDTO(m))
	}

	openCount := totalCount - resolvedCount
	if openCount < 0 {
		openCount = 0
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"messages": out,
		"counts": map[string]int64{
			"total":    totalCount,
			"unread":   unreadCount,
			"open":     openCount,
			"resolved": resolvedCount,
		},
	})
}

func (h *Handler) HandleBotAdminUpdateContact(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil || id == 0 {
		writeError(w, http.StatusBadRequest, "Invalid message ID")
		return
	}

	var body struct {
		Status     *string `json:"status"`
		AdminNotes *string `json:"adminNotes"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if body.Status == nil && body.AdminNotes == nil {
		writeError(w, http.StatusBadRequest, "Nothing to update")
		return
	}
	if h.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}

	var msg models.ContactMessage
	if err := h.DB.First(&msg, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "Contact message not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed loading contact message")
		return
	}

	updates := make(map[string]interface{})
	if body.Status != nil {
		st := strings.ToLower(strings.TrimSpace(*body.Status))
		if st != models.ContactStatusNew && st != models.ContactStatusRead && st != models.ContactStatusResolved {
			writeError(w, http.StatusBadRequest, "status must be 'new', 'read', or 'resolved'")
			return
		}
		msg.Status = st
		updates["status"] = st
	}
	if body.AdminNotes != nil {
		notes := strings.TrimSpace(*body.AdminNotes)
		if len([]rune(notes)) > 2000 {
			writeError(w, http.StatusBadRequest, "Admin notes cannot exceed 2000 characters")
			return
		}
		msg.AdminNotes = notes
		updates["admin_notes"] = notes
	}

	if err := h.DB.Model(&models.ContactMessage{}).Where("id = ?", msg.ID).Updates(updates).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "Failed updating contact message")
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"message": toContactDTO(msg),
	})
}

func (h *Handler) HandleBotAdminReplyContactDM(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil || id == 0 {
		writeError(w, http.StatusBadRequest, "Invalid message ID")
		return
	}

	var body struct {
		Reply        string `json:"reply"`
		MarkResolved *bool  `json:"markResolved"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	replyText := strings.TrimSpace(body.Reply)
	if len([]rune(replyText)) == 0 || len([]rune(replyText)) > 2000 {
		writeError(w, http.StatusBadRequest, "Reply must be between 1 and 2000 characters")
		return
	}
	if h.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}

	var msg models.ContactMessage
	if err := h.DB.First(&msg, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "Contact message not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed loading contact message")
		return
	}

	if strings.TrimSpace(msg.DiscordUserID) == "" {
		writeError(w, http.StatusBadRequest, "This submission does not have a linked Discord account — reply via email instead")
		return
	}
	if h.Session == nil {
		writeError(w, http.StatusServiceUnavailable, "Discord bot session is not connected")
		return
	}

	dmChannel, err := h.Session.UserChannelCreate(msg.DiscordUserID)
	if err != nil || dmChannel == nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("Could not open a Discord DM with this user (they may have DMs disabled): %v", err))
		return
	}

	portalURL := strings.TrimRight(auth.RequestBaseURL(r, h.BaseURL), "/")
	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("💬 Reply from PerfectOddsBot Support (Ticket #%d)", msg.ID),
		Description: replyText,
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:   "Regarding",
				Value:  truncateRunes(msg.Subject, 256),
				Inline: false,
			},
		},
		Color:     defaultEmbedColor,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Footer: &discordgo.MessageEmbedFooter{
			Text: fmt.Sprintf("Need more help? Use Contact Us at %s or email %s", portalURL, supportEmailAddress),
		},
	}

	if _, err := h.Session.ChannelMessageSendEmbed(dmChannel.ID, embed); err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("Discord rejected the DM (user may block DMs from server members): %v", err))
		return
	}

	now := time.Now().UTC()
	nextStatus := models.ContactStatusRead
	if body.MarkResolved == nil || *body.MarkResolved {
		nextStatus = models.ContactStatusResolved
	}

	msg.LastReplyText = replyText
	msg.LastRepliedAt = &now
	msg.Status = nextStatus

	if err := h.DB.Model(&models.ContactMessage{}).Where("id = ?", msg.ID).Updates(map[string]interface{}{
		"last_reply_text": replyText,
		"last_replied_at": &now,
		"status":          nextStatus,
	}).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "DM was sent, but failed saving reply log")
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":      true,
		"message": toContactDTO(msg),
	})
}

func (h *Handler) HandleBotAdminDeleteContact(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil || id == 0 {
		writeError(w, http.StatusBadRequest, "Invalid message ID")
		return
	}
	if h.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}

	res := h.DB.Delete(&models.ContactMessage{}, id)
	if res.Error != nil {
		writeError(w, http.StatusInternalServerError, "Failed deleting contact message")
		return
	}
	if res.RowsAffected == 0 {
		writeError(w, http.StatusNotFound, "Contact message not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
