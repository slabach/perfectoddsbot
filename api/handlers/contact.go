package handlers

import (
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net"
	"net/http"
	"path/filepath"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/models"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

const (
	contactRateLimitMax        = 5
	contactRateLimitWindow     = 15 * time.Minute
	ticketReplyRateLimitMax    = 15
	ticketReplyRateLimitWindow = 15 * time.Minute
	supportEmailAddress        = "admin@perfectfall.com"

	maxAttachmentsPerMessage = 4
	maxAttachmentBytes       = 5 << 20  // 5 MiB per image
	maxMultipartRequestBytes = 22 << 20 // 4 * 5 MiB + form overhead
)

var validContactCategories = map[string]string{
	"support": "Support",
	"bug":     "Bug Report",
	"feature": "Feature Request",
	"billing": "Premium / Billing",
	"privacy": "Privacy / Data",
	"other":   "Other",
}

var allowedAttachmentMIMEs = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

type parsedAttachment struct {
	Filename    string
	ContentType string
	SizeBytes   int64
	Data        []byte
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

func allowSlidingWindowHit(mu *sync.Mutex, hits map[string][]time.Time, key string, max int, window time.Duration) bool {
	now := time.Now()
	cutoff := now.Add(-window)

	mu.Lock()
	defer mu.Unlock()

	prev := hits[key]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= max {
		hits[key] = kept
		return false
	}
	hits[key] = append(kept, now)
	return true
}

func (h *Handler) allowContactSubmission(ip string) bool {
	state := h.ensureBotAdminState()
	state.contactMu.Lock()
	if state.contactHits == nil {
		state.contactHits = make(map[string][]time.Time)
	}
	state.contactMu.Unlock()
	return allowSlidingWindowHit(&state.contactMu, state.contactHits, ip, contactRateLimitMax, contactRateLimitWindow)
}

func (h *Handler) allowTicketReply(userID string) bool {
	state := h.ensureBotAdminState()
	state.ticketReplyMu.Lock()
	if state.ticketReplyHits == nil {
		state.ticketReplyHits = make(map[string][]time.Time)
	}
	state.ticketReplyMu.Unlock()
	return allowSlidingWindowHit(&state.ticketReplyMu, state.ticketReplyHits, userID, ticketReplyRateLimitMax, ticketReplyRateLimitWindow)
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

func sanitizeAttachmentFilename(raw string, defaultExt string) string {
	base := filepath.Base(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range base {
		if r < 32 || r == 127 || r == '"' || r == '\'' || r == '\\' || r == '/' || r == ';' {
			continue
		}
		b.WriteRune(r)
	}
	clean := strings.TrimSpace(b.String())
	if clean == "" || clean == "." || clean == ".." {
		return "screenshot" + defaultExt
	}
	runes := []rune(clean)
	if len(runes) > 120 {
		clean = string(runes[:120])
	}
	return clean
}

func parseMultipartAttachments(files []*multipart.FileHeader) ([]parsedAttachment, error) {
	if len(files) == 0 {
		return nil, nil
	}
	if len(files) > maxAttachmentsPerMessage {
		return nil, fmt.Errorf("You can attach up to %d screenshots per message", maxAttachmentsPerMessage)
	}

	out := make([]parsedAttachment, 0, len(files))
	for _, fh := range files {
		if fh == nil {
			continue
		}
		if fh.Size > maxAttachmentBytes {
			return nil, fmt.Errorf("Screenshot %q exceeds the 5 MB size limit", fh.Filename)
		}
		f, err := fh.Open()
		if err != nil {
			return nil, fmt.Errorf("Failed reading attachment %q", fh.Filename)
		}
		data, readErr := io.ReadAll(io.LimitReader(f, maxAttachmentBytes+1))
		_ = f.Close()
		if readErr != nil {
			return nil, fmt.Errorf("Failed reading attachment %q", fh.Filename)
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("Screenshot %q is empty", fh.Filename)
		}
		if len(data) > maxAttachmentBytes {
			return nil, fmt.Errorf("Screenshot %q exceeds the 5 MB size limit", fh.Filename)
		}

		sniffLen := len(data)
		if sniffLen > 512 {
			sniffLen = 512
		}
		mimeType := http.DetectContentType(data[:sniffLen])
		ext, ok := allowedAttachmentMIMEs[mimeType]
		if !ok {
			return nil, fmt.Errorf("Unsupported image type %q for %q — please upload PNG, JPG, WebP, or GIF screenshots", mimeType, fh.Filename)
		}

		out = append(out, parsedAttachment{
			Filename:    sanitizeAttachmentFilename(fh.Filename, ext),
			ContentType: mimeType,
			SizeBytes:   int64(len(data)),
			Data:        data,
		})
	}
	return out, nil
}

func isMultipartRequest(r *http.Request) bool {
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	return strings.HasPrefix(ct, "multipart/form-data")
}

func parseBoolString(raw string, defaultVal bool) bool {
	clean := strings.ToLower(strings.TrimSpace(raw))
	if clean == "" {
		return defaultVal
	}
	return clean == "1" || clean == "true" || clean == "yes" || clean == "on"
}

func buildTicketLinkComponents(label, targetURL string) []discordgo.MessageComponent {
	if !strings.HasPrefix(targetURL, "https://") && !strings.HasPrefix(targetURL, "http://") {
		return nil
	}
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.Button{
					Label: label,
					Style: discordgo.LinkButton,
					URL:   targetURL,
				},
			},
		},
	}
}

func buildAuthorDisplayName(sess *auth.SessionData, fallback string) string {
	if sess == nil {
		return fallback
	}
	if d := strings.TrimSpace(sess.DisplayName); d != "" {
		return truncateRunes(d, 128)
	}
	if u := strings.TrimSpace(sess.Username); u != "" {
		return truncateRunes(u, 128)
	}
	return fallback
}

func (h *Handler) sendDMWithEmbed(userID string, embed *discordgo.MessageEmbed, linkLabel, linkURL string) error {
	if h.Session == nil || strings.TrimSpace(userID) == "" {
		return errors.New("Discord session or recipient unavailable")
	}
	ch, err := h.Session.UserChannelCreate(userID)
	if err != nil || ch == nil {
		return fmt.Errorf("could not open Discord DM: %w", err)
	}
	msg := &discordgo.MessageSend{
		Embeds:     []*discordgo.MessageEmbed{embed},
		Components: buildTicketLinkComponents(linkLabel, linkURL),
	}
	if _, err := h.Session.ChannelMessageSendComplex(ch.ID, msg); err != nil {
		return fmt.Errorf("Discord rejected DM: %w", err)
	}
	return nil
}

func (h *Handler) notifyBotAdminsOfContact(msg models.ContactMessage, attachmentCount int, portalURL string) {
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
	if attachmentCount > 0 {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Attachments",
			Value:  fmt.Sprintf("%d screenshot(s) attached", attachmentCount),
			Inline: true,
		})
	}

	adminLink := fmt.Sprintf("%s/admin?section=inbox&ticket=%d", strings.TrimRight(portalURL, "/"), msg.ID)
	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("📬 New Support Ticket #%d: %s", msg.ID, truncateRunes(msg.Subject, 180)),
		Description: truncateRunes(msg.Message, 1500),
		Fields:      fields,
		Color:       defaultEmbedColor,
		Timestamp:   msg.CreatedAt.UTC().Format(time.RFC3339),
		Footer: &discordgo.MessageEmbedFooter{
			Text: fmt.Sprintf("Reply in Bot Admin Inbox • %s", adminLink),
		},
	}

	for _, adminID := range h.Auth.BotAdminIDs {
		if err := h.sendDMWithEmbed(adminID, embed, "Open Ticket in Admin Inbox", adminLink); err != nil {
			log.Printf("contact notify: unable to DM admin %s: %v", adminID, err)
		}
	}
}

func (h *Handler) notifyUserTicketCreated(msg models.ContactMessage, portalURL string) {
	if h.Session == nil || strings.TrimSpace(msg.DiscordUserID) == "" {
		return
	}
	ticketURL := fmt.Sprintf("%s/inbox/%d", strings.TrimRight(portalURL, "/"), msg.ID)
	embed := &discordgo.MessageEmbed{
		Title: fmt.Sprintf("🎫 Support Ticket #%d Created", msg.ID),
		Description: fmt.Sprintf(
			"We received your ticket **%s**.\n\nYou can view updates, attach additional screenshots, and reply directly inside the web portal:",
			truncateRunes(msg.Subject, 200),
		),
		Fields: []*discordgo.MessageEmbedField{
			{Name: "Ticket Link", Value: ticketURL, Inline: false},
		},
		Color:     defaultEmbedColor,
		Timestamp: msg.CreatedAt.UTC().Format(time.RFC3339),
		Footer: &discordgo.MessageEmbedFooter{
			Text: "Replies happen in your Support Inbox on the web portal",
		},
	}

	if err := h.sendDMWithEmbed(msg.DiscordUserID, embed, "View Ticket in Portal", ticketURL); err != nil {
		log.Printf("contact notify: unable to DM user %s for ticket #%d: %v", msg.DiscordUserID, msg.ID, err)
	}
}

func (h *Handler) notifyBotAdminsOfUserReply(ticket models.ContactMessage, reply models.ContactReply, attachmentCount int, portalURL string) {
	if h.Session == nil || h.Auth == nil || len(h.Auth.BotAdminIDs) == 0 {
		return
	}
	adminLink := fmt.Sprintf("%s/admin?section=inbox&ticket=%d", strings.TrimRight(portalURL, "/"), ticket.ID)
	desc := strings.TrimSpace(reply.Body)
	if desc == "" && attachmentCount > 0 {
		desc = fmt.Sprintf("_(Sent %d screenshot(s))_", attachmentCount)
	}
	fields := []*discordgo.MessageEmbedField{
		{Name: "From", Value: truncateRunes(reply.AuthorName, 256), Inline: true},
		{Name: "Ticket", Value: fmt.Sprintf("#%d", ticket.ID), Inline: true},
	}
	if attachmentCount > 0 {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Screenshots",
			Value:  fmt.Sprintf("%d attached", attachmentCount),
			Inline: true,
		})
	}
	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("💬 User Reply on Ticket #%d: %s", ticket.ID, truncateRunes(ticket.Subject, 170)),
		Description: truncateRunes(desc, 1500),
		Fields:      fields,
		Color:       defaultEmbedColor,
		Timestamp:   reply.CreatedAt.UTC().Format(time.RFC3339),
		Footer: &discordgo.MessageEmbedFooter{
			Text: fmt.Sprintf("View & reply in Bot Admin Inbox • %s", adminLink),
		},
	}
	for _, adminID := range h.Auth.BotAdminIDs {
		if err := h.sendDMWithEmbed(adminID, embed, "Open Ticket in Admin Inbox", adminLink); err != nil {
			log.Printf("contact reply notify: unable to DM admin %s: %v", adminID, err)
		}
	}
}

func (h *Handler) notifyUserAdminReply(ticket models.ContactMessage, reply models.ContactReply, attachmentCount int, portalURL string) (bool, string) {
	if strings.TrimSpace(ticket.DiscordUserID) == "" {
		return false, "Ticket has no linked Discord user"
	}
	if h.Session == nil {
		return false, "Discord bot session is not connected"
	}

	ticketURL := fmt.Sprintf("%s/inbox/%d", strings.TrimRight(portalURL, "/"), ticket.ID)
	desc := strings.TrimSpace(reply.Body)
	if desc == "" && attachmentCount > 0 {
		desc = fmt.Sprintf("_(Support attached %d screenshot(s) in the portal.)_", attachmentCount)
	} else {
		desc = truncateRunes(desc, 1500)
	}

	fields := []*discordgo.MessageEmbedField{
		{Name: "Regarding", Value: truncateRunes(ticket.Subject, 256), Inline: false},
		{Name: "From", Value: truncateRunes(reply.AuthorName, 128) + " (Support)", Inline: true},
	}
	if attachmentCount > 0 {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Screenshots",
			Value:  fmt.Sprintf("%d screenshot(s) — view in portal", attachmentCount),
			Inline: true,
		})
	}
	fields = append(fields, &discordgo.MessageEmbedField{
		Name:   "Reply in Portal",
		Value:  ticketURL,
		Inline: false,
	})

	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("💬 New Support Reply (Ticket #%d)", ticket.ID),
		Description: desc,
		Fields:      fields,
		Color:       defaultEmbedColor,
		Timestamp:   reply.CreatedAt.UTC().Format(time.RFC3339),
		Footer: &discordgo.MessageEmbedFooter{
			Text: "Open your Support Inbox in the web portal to view screenshots & reply",
		},
	}

	if err := h.sendDMWithEmbed(ticket.DiscordUserID, embed, "View & Reply in Portal", ticketURL); err != nil {
		return false, err.Error()
	}
	return true, ""
}

func (h *Handler) HandleSubmitContact(w http.ResponseWriter, r *http.Request) {
	var (
		category     string
		subject      string
		message      string
		contactName  string
		contactEmail string
		guildID      string
		guildName    string
		website      string
		attachments  []parsedAttachment
	)

	// Optional verified session enrichment (never trust client-supplied Discord IDs).
	var sess *auth.SessionData
	if h.Auth != nil {
		if verified, vErr := h.Auth.SessionFromRequest(r); vErr == nil {
			sess = verified
		}
	}

	if isMultipartRequest(r) {
		r.Body = http.MaxBytesReader(w, r.Body, maxMultipartRequestBytes)
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeError(w, http.StatusBadRequest, "Upload too large or invalid form data (max 4 screenshots, 5 MB each)")
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}

		category = r.FormValue("category")
		subject = r.FormValue("subject")
		message = r.FormValue("message")
		contactName = r.FormValue("contactName")
		contactEmail = r.FormValue("contactEmail")
		guildID = r.FormValue("guildId")
		guildName = r.FormValue("guildName")
		website = r.FormValue("website")

		var files []*multipart.FileHeader
		if r.MultipartForm != nil {
			files = r.MultipartForm.File["attachments"]
		}
		if len(files) > 0 && sess == nil {
			writeError(w, http.StatusBadRequest, "Please sign in with Discord to attach screenshots")
			return
		}
		var attErr error
		attachments, attErr = parseMultipartAttachments(files)
		if attErr != nil {
			writeError(w, http.StatusBadRequest, attErr.Error())
			return
		}
	} else {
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
		category = body.Category
		subject = body.Subject
		message = body.Message
		contactName = body.ContactName
		contactEmail = body.ContactEmail
		guildID = body.GuildID
		guildName = body.GuildName
		website = body.Website
	}

	// Silently accept honeypot bot submissions without saving or notifying.
	if strings.TrimSpace(website) != "" {
		writeJSON(w, http.StatusCreated, map[string]interface{}{
			"ok": true,
			"id": 0,
		})
		return
	}

	category = normalizeContactCategory(category)
	subject = strings.TrimSpace(subject)
	message = strings.TrimSpace(message)
	contactName = strings.TrimSpace(contactName)
	contactEmail = strings.TrimSpace(contactEmail)
	guildID = strings.TrimSpace(guildID)
	guildName = strings.TrimSpace(guildName)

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

	now := time.Now().UTC()
	record := models.ContactMessage{
		Category:      category,
		Subject:       subject,
		Message:       message,
		ContactName:   contactName,
		ContactEmail:  contactEmail,
		GuildID:       guildID,
		GuildName:     guildName,
		Status:        models.ContactStatusNew,
		Locked:        false,
		AdminUnread:   true,
		UserUnread:    false,
		LastMessageAt: &now,
		LastMessageBy: models.ContactAuthorUser,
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

	var saveErr error
	if len(attachments) > 0 {
		saveErr = h.DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(&record).Error; err != nil {
				return err
			}
			for _, att := range attachments {
				row := models.ContactAttachment{
					ContactMessageID:  record.ID,
					UploaderDiscordID: record.DiscordUserID,
					Filename:          att.Filename,
					ContentType:       att.ContentType,
					SizeBytes:         att.SizeBytes,
					Data:              att.Data,
				}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
			}
			return nil
		})
	} else {
		saveErr = h.DB.Create(&record).Error
	}
	if saveErr != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save contact message")
		return
	}

	portalURL := auth.RequestBaseURL(r, h.BaseURL)
	go h.notifyBotAdminsOfContact(record, len(attachments), portalURL)
	if record.DiscordUserID != "" {
		go h.notifyUserTicketCreated(record, portalURL)
	}

	resp := map[string]interface{}{
		"ok": true,
		"id": record.ID,
	}
	if record.DiscordUserID != "" {
		resp["ticketUrl"] = fmt.Sprintf("/inbox/%d", record.ID)
	}
	writeJSON(w, http.StatusCreated, resp)
}

type ticketAttachmentDTO struct {
	ID          uint      `json:"id"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"contentType"`
	SizeBytes   int64     `json:"sizeBytes"`
	URL         string    `json:"url"`
	CreatedAt   time.Time `json:"createdAt"`
}

type ticketReplyDTO struct {
	ID              uint                  `json:"id"`
	AuthorRole      string                `json:"authorRole"`
	AuthorDiscordID string                `json:"authorDiscordId,omitempty"`
	AuthorName      string                `json:"authorName"`
	Body            string                `json:"body"`
	SentViaDM       bool                  `json:"sentViaDm"`
	CreatedAt       time.Time             `json:"createdAt"`
	Attachments     []ticketAttachmentDTO `json:"attachments"`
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
	Locked          bool       `json:"locked"`
	AdminUnread     bool       `json:"adminUnread"`
	UserUnread      bool       `json:"userUnread"`
	AdminNotes      string     `json:"adminNotes"`
	LastReplyText   string     `json:"lastReplyText"`
	LastRepliedAt   *time.Time `json:"lastRepliedAt,omitempty"`
	LastMessageAt   *time.Time `json:"lastMessageAt,omitempty"`
	LastMessageBy   string     `json:"lastMessageBy"`
	ReplyCount      int64      `json:"replyCount"`
	AttachmentCount int64      `json:"attachmentCount"`
	CreatedAt       time.Time  `json:"createdAt"`
}

type userTicketDTO struct {
	ID              uint       `json:"id"`
	Category        string     `json:"category"`
	Subject         string     `json:"subject"`
	Message         string     `json:"message"`
	GuildID         string     `json:"guildId"`
	GuildName       string     `json:"guildName"`
	Status          string     `json:"status"`
	Locked          bool       `json:"locked"`
	UserUnread      bool       `json:"userUnread"`
	LastMessageAt   *time.Time `json:"lastMessageAt,omitempty"`
	LastMessageBy   string     `json:"lastMessageBy"`
	ReplyCount      int64      `json:"replyCount"`
	AttachmentCount int64      `json:"attachmentCount"`
	CreatedAt       time.Time  `json:"createdAt"`
}

type ticketAggregateCounts struct {
	Replies     map[uint]int64
	Attachments map[uint]int64
}

func (h *Handler) loadTicketAggregateCounts(ticketIDs []uint) ticketAggregateCounts {
	out := ticketAggregateCounts{
		Replies:     make(map[uint]int64, len(ticketIDs)),
		Attachments: make(map[uint]int64, len(ticketIDs)),
	}
	if h.DB == nil || len(ticketIDs) == 0 {
		return out
	}

	type countRow struct {
		ContactMessageID uint
		Cnt              int64
	}
	var replyRows []countRow
	h.DB.Model(&models.ContactReply{}).
		Select("contact_message_id, COUNT(*) AS cnt").
		Where("contact_message_id IN ?", ticketIDs).
		Group("contact_message_id").
		Scan(&replyRows)
	for _, r := range replyRows {
		out.Replies[r.ContactMessageID] = r.Cnt
	}

	var attRows []countRow
	h.DB.Model(&models.ContactAttachment{}).
		Select("contact_message_id, COUNT(*) AS cnt").
		Where("contact_message_id IN ?", ticketIDs).
		Group("contact_message_id").
		Scan(&attRows)
	for _, r := range attRows {
		out.Attachments[r.ContactMessageID] = r.Cnt
	}
	return out
}

type attachmentMetaRow struct {
	ID               uint
	CreatedAt        time.Time
	ContactMessageID uint
	ContactReplyID   *uint
	Filename         string
	ContentType      string
	SizeBytes        int64
}

func (h *Handler) loadTicketThreadParts(ticketID uint, urlPrefix string) ([]ticketAttachmentDTO, []ticketReplyDTO) {
	var replies []models.ContactReply
	h.DB.Where("contact_message_id = ?", ticketID).Order("created_at ASC, id ASC").Find(&replies)

	// Project metadata columns only — never load MEDIUMBLOB `data` when viewing threads.
	var attMetas []attachmentMetaRow
	h.DB.Model(&models.ContactAttachment{}).
		Select("id, created_at, contact_message_id, contact_reply_id, filename, content_type, size_bytes").
		Where("contact_message_id = ?", ticketID).
		Order("id ASC").
		Scan(&attMetas)

	rootAtts := make([]ticketAttachmentDTO, 0)
	replyAtts := make(map[uint][]ticketAttachmentDTO)
	for _, am := range attMetas {
		dto := ticketAttachmentDTO{
			ID:          am.ID,
			Filename:    am.Filename,
			ContentType: am.ContentType,
			SizeBytes:   am.SizeBytes,
			URL:         fmt.Sprintf("%s/%d/attachments/%d", urlPrefix, ticketID, am.ID),
			CreatedAt:   am.CreatedAt,
		}
		if am.ContactReplyID == nil {
			rootAtts = append(rootAtts, dto)
		} else {
			replyAtts[*am.ContactReplyID] = append(replyAtts[*am.ContactReplyID], dto)
		}
	}

	replyDTOs := make([]ticketReplyDTO, 0, len(replies))
	for _, rep := range replies {
		atts := replyAtts[rep.ID]
		if atts == nil {
			atts = []ticketAttachmentDTO{}
		}
		authorName := strings.TrimSpace(rep.AuthorName)
		if authorName == "" {
			if rep.AuthorRole == models.ContactAuthorAdmin {
				authorName = "Support"
			} else {
				authorName = "User"
			}
		}
		replyDTOs = append(replyDTOs, ticketReplyDTO{
			ID:              rep.ID,
			AuthorRole:      rep.AuthorRole,
			AuthorDiscordID: rep.AuthorDiscordID,
			AuthorName:      authorName,
			Body:            rep.Body,
			SentViaDM:       rep.SentViaDM,
			CreatedAt:       rep.CreatedAt,
			Attachments:     atts,
		})
	}

	return rootAtts, replyDTOs
}

func toContactDTO(m models.ContactMessage, replyCount, attachmentCount int64) contactMessageDTO {
	lastAt := m.LastMessageAt
	if lastAt == nil {
		if m.LastRepliedAt != nil {
			lastAt = m.LastRepliedAt
		} else {
			ts := m.CreatedAt
			lastAt = &ts
		}
	}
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
		Locked:          m.Locked,
		AdminUnread:     m.AdminUnread,
		UserUnread:      m.UserUnread,
		AdminNotes:      m.AdminNotes,
		LastReplyText:   m.LastReplyText,
		LastRepliedAt:   m.LastRepliedAt,
		LastMessageAt:   lastAt,
		LastMessageBy:   m.LastMessageBy,
		ReplyCount:      replyCount,
		AttachmentCount: attachmentCount,
		CreatedAt:       m.CreatedAt,
	}
}

func toUserTicketDTO(m models.ContactMessage, replyCount, attachmentCount int64) userTicketDTO {
	lastAt := m.LastMessageAt
	if lastAt == nil {
		if m.LastRepliedAt != nil {
			lastAt = m.LastRepliedAt
		} else {
			ts := m.CreatedAt
			lastAt = &ts
		}
	}
	return userTicketDTO{
		ID:              m.ID,
		Category:        m.Category,
		Subject:         m.Subject,
		Message:         m.Message,
		GuildID:         m.GuildID,
		GuildName:       m.GuildName,
		Status:          m.Status,
		Locked:          m.Locked,
		UserUnread:      m.UserUnread,
		LastMessageAt:   lastAt,
		LastMessageBy:   m.LastMessageBy,
		ReplyCount:      replyCount,
		AttachmentCount: attachmentCount,
		CreatedAt:       m.CreatedAt,
	}
}

// ==================== USER SUPPORT INBOX ENDPOINTS ====================

func (h *Handler) HandleListMyTickets(w http.ResponseWriter, r *http.Request) {
	sess := auth.GetSession(r)
	if sess == nil || strings.TrimSpace(sess.UserID) == "" {
		writeError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	if h.DB == nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"tickets": []userTicketDTO{},
			"counts":  map[string]int64{"total": 0, "open": 0, "resolved": 0, "unread": 0},
		})
		return
	}

	statusFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))

	var totalCount, resolvedCount, unreadCount int64
	base := h.DB.Model(&models.ContactMessage{}).Where("discord_user_id = ?", sess.UserID)
	base.Count(&totalCount)
	h.DB.Model(&models.ContactMessage{}).Where("discord_user_id = ? AND status = ?", sess.UserID, models.ContactStatusResolved).Count(&resolvedCount)
	h.DB.Model(&models.ContactMessage{}).Where("discord_user_id = ? AND user_unread = ?", sess.UserID, true).Count(&unreadCount)

	tx := h.DB.Model(&models.ContactMessage{}).Where("discord_user_id = ?", sess.UserID)
	switch statusFilter {
	case "open":
		tx = tx.Where("status <> ?", models.ContactStatusResolved)
	case "resolved":
		tx = tx.Where("status = ?", models.ContactStatusResolved)
	}

	var rows []models.ContactMessage
	tx.Order("COALESCE(last_message_at, created_at) DESC").Limit(100).Find(&rows)

	ids := make([]uint, 0, len(rows))
	for _, m := range rows {
		ids = append(ids, m.ID)
	}
	aggs := h.loadTicketAggregateCounts(ids)

	out := make([]userTicketDTO, 0, len(rows))
	for _, m := range rows {
		out = append(out, toUserTicketDTO(m, aggs.Replies[m.ID], aggs.Attachments[m.ID]))
	}

	openCount := totalCount - resolvedCount
	if openCount < 0 {
		openCount = 0
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"tickets": out,
		"counts": map[string]int64{
			"total":    totalCount,
			"open":     openCount,
			"resolved": resolvedCount,
			"unread":   unreadCount,
		},
	})
}

func (h *Handler) HandleGetMyTicket(w http.ResponseWriter, r *http.Request) {
	sess := auth.GetSession(r)
	if sess == nil || strings.TrimSpace(sess.UserID) == "" {
		writeError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	id, err := strconv.ParseUint(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil || id == 0 {
		writeError(w, http.StatusBadRequest, "Invalid ticket ID")
		return
	}
	if h.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}

	var ticket models.ContactMessage
	if err := h.DB.First(&ticket, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "Ticket not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed loading ticket")
		return
	}
	if ticket.DiscordUserID == "" || ticket.DiscordUserID != sess.UserID {
		writeError(w, http.StatusNotFound, "Ticket not found")
		return
	}

	if ticket.UserUnread {
		ticket.UserUnread = false
		_ = h.DB.Model(&models.ContactMessage{}).Where("id = ?", ticket.ID).Update("user_unread", false).Error
	}

	rootAtts, replies := h.loadTicketThreadParts(ticket.ID, "/api/tickets")
	totalAtts := int64(len(rootAtts))
	for _, rep := range replies {
		totalAtts += int64(len(rep.Attachments))
	}

	var unreadTicketsCount int64
	h.DB.Model(&models.ContactMessage{}).
		Where("discord_user_id = ? AND user_unread = ?", sess.UserID, true).
		Count(&unreadTicketsCount)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ticket":             toUserTicketDTO(ticket, int64(len(replies)), totalAtts),
		"attachments":        rootAtts,
		"replies":            replies,
		"unreadTicketsCount": unreadTicketsCount,
	})
}

func (h *Handler) HandleReplyMyTicket(w http.ResponseWriter, r *http.Request) {
	sess := auth.GetSession(r)
	if sess == nil || strings.TrimSpace(sess.UserID) == "" {
		writeError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	id, err := strconv.ParseUint(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil || id == 0 {
		writeError(w, http.StatusBadRequest, "Invalid ticket ID")
		return
	}
	if h.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}

	var ticket models.ContactMessage
	if err := h.DB.First(&ticket, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "Ticket not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed loading ticket")
		return
	}
	if ticket.DiscordUserID == "" || ticket.DiscordUserID != sess.UserID {
		writeError(w, http.StatusNotFound, "Ticket not found")
		return
	}
	if ticket.Locked {
		writeError(w, http.StatusForbidden, "This ticket has been locked by support and can no longer receive replies")
		return
	}

	if !h.allowTicketReply(sess.UserID) {
		writeError(w, http.StatusTooManyRequests, "You are replying too quickly. Please wait a few minutes before sending another message.")
		return
	}

	var (
		replyText   string
		attachments []parsedAttachment
	)
	if isMultipartRequest(r) {
		r.Body = http.MaxBytesReader(w, r.Body, maxMultipartRequestBytes)
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeError(w, http.StatusBadRequest, "Upload too large or invalid form data (max 4 screenshots, 5 MB each)")
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		replyText = r.FormValue("body")
		if strings.TrimSpace(replyText) == "" {
			replyText = r.FormValue("reply")
		}
		var files []*multipart.FileHeader
		if r.MultipartForm != nil {
			files = r.MultipartForm.File["attachments"]
		}
		var attErr error
		attachments, attErr = parseMultipartAttachments(files)
		if attErr != nil {
			writeError(w, http.StatusBadRequest, attErr.Error())
			return
		}
	} else {
		var body struct {
			Body  string `json:"body"`
			Reply string `json:"reply"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid JSON payload")
			return
		}
		replyText = body.Body
		if strings.TrimSpace(replyText) == "" {
			replyText = body.Reply
		}
	}

	replyText = strings.TrimSpace(replyText)
	if len([]rune(replyText)) == 0 && len(attachments) == 0 {
		writeError(w, http.StatusBadRequest, "Please enter a reply message or attach at least one screenshot")
		return
	}
	if len([]rune(replyText)) > 3000 {
		writeError(w, http.StatusBadRequest, "Reply cannot exceed 3000 characters")
		return
	}

	now := time.Now().UTC()
	authorName := buildAuthorDisplayName(sess, "User")
	reply := models.ContactReply{
		CreatedAt:        now,
		ContactMessageID: ticket.ID,
		AuthorRole:       models.ContactAuthorUser,
		AuthorDiscordID:  sess.UserID,
		AuthorName:       authorName,
		Body:             replyText,
	}

	nextStatus := ticket.Status
	if ticket.Status == models.ContactStatusResolved || ticket.Status == "" {
		nextStatus = models.ContactStatusNew
	}

	var savedAtts []ticketAttachmentDTO
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&reply).Error; err != nil {
			return err
		}
		for _, att := range attachments {
			repID := reply.ID
			row := models.ContactAttachment{
				CreatedAt:         now,
				ContactMessageID:  ticket.ID,
				ContactReplyID:    &repID,
				UploaderDiscordID: sess.UserID,
				Filename:          att.Filename,
				ContentType:       att.ContentType,
				SizeBytes:         att.SizeBytes,
				Data:              att.Data,
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			savedAtts = append(savedAtts, ticketAttachmentDTO{
				ID:          row.ID,
				Filename:    row.Filename,
				ContentType: row.ContentType,
				SizeBytes:   row.SizeBytes,
				URL:         fmt.Sprintf("/api/tickets/%d/attachments/%d", ticket.ID, row.ID),
				CreatedAt:   row.CreatedAt,
			})
		}

		updates := map[string]interface{}{
			"admin_unread":    true,
			"user_unread":     false,
			"last_message_at": &now,
			"last_message_by": models.ContactAuthorUser,
			"status":          nextStatus,
		}
		return tx.Model(&models.ContactMessage{}).Where("id = ?", ticket.ID).Updates(updates).Error
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed saving ticket reply")
		return
	}

	ticket.AdminUnread = true
	ticket.UserUnread = false
	ticket.LastMessageAt = &now
	ticket.LastMessageBy = models.ContactAuthorUser
	ticket.Status = nextStatus

	if savedAtts == nil {
		savedAtts = []ticketAttachmentDTO{}
	}

	portalURL := auth.RequestBaseURL(r, h.BaseURL)
	go h.notifyBotAdminsOfUserReply(ticket, reply, len(savedAtts), portalURL)

	aggs := h.loadTicketAggregateCounts([]uint{ticket.ID})
	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"ok": true,
		"reply": ticketReplyDTO{
			ID:              reply.ID,
			AuthorRole:      reply.AuthorRole,
			AuthorDiscordID: reply.AuthorDiscordID,
			AuthorName:      reply.AuthorName,
			Body:            reply.Body,
			SentViaDM:       reply.SentViaDM,
			CreatedAt:       reply.CreatedAt,
			Attachments:     savedAtts,
		},
		"ticket": toUserTicketDTO(ticket, aggs.Replies[ticket.ID], aggs.Attachments[ticket.ID]),
	})
}

func (h *Handler) HandleUpdateMyTicket(w http.ResponseWriter, r *http.Request) {
	sess := auth.GetSession(r)
	if sess == nil || strings.TrimSpace(sess.UserID) == "" {
		writeError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	id, err := strconv.ParseUint(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil || id == 0 {
		writeError(w, http.StatusBadRequest, "Invalid ticket ID")
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	st := strings.ToLower(strings.TrimSpace(body.Status))
	if st == "open" {
		st = models.ContactStatusRead
	}
	if st != models.ContactStatusResolved && st != models.ContactStatusRead {
		writeError(w, http.StatusBadRequest, "status must be 'resolved' or 'open'")
		return
	}
	if h.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}

	var ticket models.ContactMessage
	if err := h.DB.First(&ticket, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "Ticket not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed loading ticket")
		return
	}
	if ticket.DiscordUserID == "" || ticket.DiscordUserID != sess.UserID {
		writeError(w, http.StatusNotFound, "Ticket not found")
		return
	}
	if ticket.Locked {
		writeError(w, http.StatusForbidden, "This ticket has been locked by support")
		return
	}

	updates := map[string]interface{}{
		"status":      st,
		"user_unread": false,
	}
	if st == models.ContactStatusResolved {
		updates["admin_unread"] = false
		ticket.AdminUnread = false
	}
	ticket.Status = st
	ticket.UserUnread = false

	if err := h.DB.Model(&models.ContactMessage{}).Where("id = ?", ticket.ID).Updates(updates).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "Failed updating ticket")
		return
	}

	aggs := h.loadTicketAggregateCounts([]uint{ticket.ID})
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":     true,
		"ticket": toUserTicketDTO(ticket, aggs.Replies[ticket.ID], aggs.Attachments[ticket.ID]),
	})
}

func (h *Handler) HandleGetTicketAttachment(w http.ResponseWriter, r *http.Request) {
	sess := auth.GetSession(r)
	if sess == nil || strings.TrimSpace(sess.UserID) == "" {
		writeError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	ticketID, err := strconv.ParseUint(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil || ticketID == 0 {
		writeError(w, http.StatusBadRequest, "Invalid ticket ID")
		return
	}
	attID, err := strconv.ParseUint(strings.TrimSpace(r.PathValue("attachmentId")), 10, 64)
	if err != nil || attID == 0 {
		writeError(w, http.StatusBadRequest, "Invalid attachment ID")
		return
	}
	if h.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}

	var ticket models.ContactMessage
	if err := h.DB.Select("id, discord_user_id").First(&ticket, ticketID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "Attachment not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed loading ticket")
		return
	}

	isAdmin := h.Auth != nil && h.Auth.IsBotAdmin(sess.UserID)
	isOwner := ticket.DiscordUserID != "" && ticket.DiscordUserID == sess.UserID
	if !isAdmin && !isOwner {
		writeError(w, http.StatusNotFound, "Attachment not found")
		return
	}

	var att models.ContactAttachment
	if err := h.DB.Where("id = ? AND contact_message_id = ?", attID, ticket.ID).First(&att).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "Attachment not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed loading attachment")
		return
	}

	contentType := att.ContentType
	if _, ok := allowedAttachmentMIMEs[contentType]; !ok {
		contentType = "application/octet-stream"
	}
	disposition := "inline"
	if r.URL.Query().Get("download") == "1" {
		disposition = "attachment"
	}
	safeName := sanitizeAttachmentFilename(att.Filename, ".png")

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disposition, safeName))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(att.Data)
}

// ==================== BOT ADMIN TICKET INBOX ENDPOINTS ====================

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
	h.DB.Model(&models.ContactMessage{}).Where("admin_unread = ?", true).Count(&unreadCount)
	h.DB.Model(&models.ContactMessage{}).Where("status = ?", models.ContactStatusResolved).Count(&resolvedCount)

	tx := h.DB.Model(&models.ContactMessage{})
	switch statusFilter {
	case "new", "unread":
		tx = tx.Where("admin_unread = ?", true)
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
	tx.Order("COALESCE(last_message_at, created_at) DESC").Limit(100).Find(&rows)

	ids := make([]uint, 0, len(rows))
	for _, m := range rows {
		ids = append(ids, m.ID)
	}
	aggs := h.loadTicketAggregateCounts(ids)

	out := make([]contactMessageDTO, 0, len(rows))
	for _, m := range rows {
		out = append(out, toContactDTO(m, aggs.Replies[m.ID], aggs.Attachments[m.ID]))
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

func (h *Handler) HandleBotAdminGetContact(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil || id == 0 {
		writeError(w, http.StatusBadRequest, "Invalid ticket ID")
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

	if msg.AdminUnread || msg.Status == models.ContactStatusNew {
		updates := map[string]interface{}{"admin_unread": false}
		msg.AdminUnread = false
		if msg.Status == models.ContactStatusNew {
			updates["status"] = models.ContactStatusRead
			msg.Status = models.ContactStatusRead
		}
		_ = h.DB.Model(&models.ContactMessage{}).Where("id = ?", msg.ID).Updates(updates).Error
	}

	rootAtts, replies := h.loadTicketThreadParts(msg.ID, "/api/bot-admin/contact")
	totalAtts := int64(len(rootAtts))
	for _, rep := range replies {
		totalAtts += int64(len(rep.Attachments))
	}

	var unreadContactCount int64
	h.DB.Model(&models.ContactMessage{}).Where("admin_unread = ?", true).Count(&unreadContactCount)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ticket":             toContactDTO(msg, int64(len(replies)), totalAtts),
		"attachments":        rootAtts,
		"replies":            replies,
		"unreadContactCount": unreadContactCount,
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
		Locked     *bool   `json:"locked"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if body.Status == nil && body.AdminNotes == nil && body.Locked == nil {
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
		unreadVal := st == models.ContactStatusNew
		msg.AdminUnread = unreadVal
		updates["admin_unread"] = unreadVal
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
	if body.Locked != nil {
		msg.Locked = *body.Locked
		updates["locked"] = *body.Locked
	}

	if err := h.DB.Model(&models.ContactMessage{}).Where("id = ?", msg.ID).Updates(updates).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "Failed updating contact message")
		return
	}

	aggs := h.loadTicketAggregateCounts([]uint{msg.ID})
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"message": toContactDTO(msg, aggs.Replies[msg.ID], aggs.Attachments[msg.ID]),
	})
}

func (h *Handler) HandleBotAdminReplyContact(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil || id == 0 {
		writeError(w, http.StatusBadRequest, "Invalid ticket ID")
		return
	}
	if h.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}

	var (
		replyText          string
		markResolved       bool
		sendDmNotification = true
		attachments        []parsedAttachment
	)

	if isMultipartRequest(r) {
		r.Body = http.MaxBytesReader(w, r.Body, maxMultipartRequestBytes)
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeError(w, http.StatusBadRequest, "Upload too large or invalid form data (max 4 screenshots, 5 MB each)")
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		replyText = r.FormValue("reply")
		if strings.TrimSpace(replyText) == "" {
			replyText = r.FormValue("body")
		}
		markResolved = parseBoolString(r.FormValue("markResolved"), false)
		sendDmNotification = parseBoolString(r.FormValue("sendDmNotification"), true)

		var files []*multipart.FileHeader
		if r.MultipartForm != nil {
			files = r.MultipartForm.File["attachments"]
		}
		var attErr error
		attachments, attErr = parseMultipartAttachments(files)
		if attErr != nil {
			writeError(w, http.StatusBadRequest, attErr.Error())
			return
		}
	} else {
		var body struct {
			Reply              string `json:"reply"`
			Body               string `json:"body"`
			MarkResolved       *bool  `json:"markResolved"`
			SendDmNotification *bool  `json:"sendDmNotification"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid JSON payload")
			return
		}
		replyText = body.Reply
		if strings.TrimSpace(replyText) == "" {
			replyText = body.Body
		}
		if body.MarkResolved != nil {
			markResolved = *body.MarkResolved
		}
		if body.SendDmNotification != nil {
			sendDmNotification = *body.SendDmNotification
		}
	}

	replyText = strings.TrimSpace(replyText)
	if len([]rune(replyText)) == 0 && len(attachments) == 0 {
		writeError(w, http.StatusBadRequest, "Please enter a reply message or attach at least one screenshot")
		return
	}
	if len([]rune(replyText)) > 3000 {
		writeError(w, http.StatusBadRequest, "Reply cannot exceed 3000 characters")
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

	sess := auth.GetSession(r)
	authorDiscordID := ""
	if sess != nil {
		authorDiscordID = sess.UserID
	}
	authorName := buildAuthorDisplayName(sess, "Support")

	now := time.Now().UTC()
	nextStatus := models.ContactStatusRead
	if markResolved {
		nextStatus = models.ContactStatusResolved
	}

	userUnread := strings.TrimSpace(msg.DiscordUserID) != ""
	replySummary := replyText
	if replySummary == "" && len(attachments) > 0 {
		replySummary = fmt.Sprintf("[%d screenshot(s) sent]", len(attachments))
	}

	reply := models.ContactReply{
		CreatedAt:        now,
		ContactMessageID: msg.ID,
		AuthorRole:       models.ContactAuthorAdmin,
		AuthorDiscordID:  authorDiscordID,
		AuthorName:       authorName,
		Body:             replyText,
		SentViaDM:        false,
	}

	var savedAtts []ticketAttachmentDTO
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&reply).Error; err != nil {
			return err
		}
		for _, att := range attachments {
			repID := reply.ID
			row := models.ContactAttachment{
				CreatedAt:         now,
				ContactMessageID:  msg.ID,
				ContactReplyID:    &repID,
				UploaderDiscordID: authorDiscordID,
				Filename:          att.Filename,
				ContentType:       att.ContentType,
				SizeBytes:         att.SizeBytes,
				Data:              att.Data,
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			savedAtts = append(savedAtts, ticketAttachmentDTO{
				ID:          row.ID,
				Filename:    row.Filename,
				ContentType: row.ContentType,
				SizeBytes:   row.SizeBytes,
				URL:         fmt.Sprintf("/api/bot-admin/contact/%d/attachments/%d", msg.ID, row.ID),
				CreatedAt:   row.CreatedAt,
			})
		}

		return tx.Model(&models.ContactMessage{}).Where("id = ?", msg.ID).Updates(map[string]interface{}{
			"last_reply_text": replySummary,
			"last_replied_at": &now,
			"last_message_at": &now,
			"last_message_by": models.ContactAuthorAdmin,
			"status":          nextStatus,
			"admin_unread":    false,
			"user_unread":     userUnread,
		}).Error
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed saving reply")
		return
	}

	if savedAtts == nil {
		savedAtts = []ticketAttachmentDTO{}
	}

	dmSent := false
	dmWarning := ""
	if sendDmNotification && strings.TrimSpace(msg.DiscordUserID) != "" {
		portalURL := auth.RequestBaseURL(r, h.BaseURL)
		dmSent, dmWarning = h.notifyUserAdminReply(msg, reply, len(savedAtts), portalURL)
		if dmSent {
			reply.SentViaDM = true
			_ = h.DB.Model(&models.ContactReply{}).Where("id = ?", reply.ID).Update("sent_via_dm", true).Error
		}
	}

	msg.LastReplyText = replySummary
	msg.LastRepliedAt = &now
	msg.LastMessageAt = &now
	msg.LastMessageBy = models.ContactAuthorAdmin
	msg.Status = nextStatus
	msg.AdminUnread = false
	msg.UserUnread = userUnread

	aggs := h.loadTicketAggregateCounts([]uint{msg.ID})
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok": true,
		"reply": ticketReplyDTO{
			ID:              reply.ID,
			AuthorRole:      reply.AuthorRole,
			AuthorDiscordID: reply.AuthorDiscordID,
			AuthorName:      reply.AuthorName,
			Body:            reply.Body,
			SentViaDM:       reply.SentViaDM,
			CreatedAt:       reply.CreatedAt,
			Attachments:     savedAtts,
		},
		"ticket":    toContactDTO(msg, aggs.Replies[msg.ID], aggs.Attachments[msg.ID]),
		"message":   toContactDTO(msg, aggs.Replies[msg.ID], aggs.Attachments[msg.ID]),
		"dmSent":    dmSent,
		"dmWarning": dmWarning,
	})
}

// HandleBotAdminReplyContactDM preserves the legacy DM-only endpoint while recording
// the reply in the unified two-way ticket thread.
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

	sess := auth.GetSession(r)
	authorDiscordID := ""
	if sess != nil {
		authorDiscordID = sess.UserID
	}
	authorName := buildAuthorDisplayName(sess, "Support")

	now := time.Now().UTC()
	reply := models.ContactReply{
		CreatedAt:        now,
		ContactMessageID: msg.ID,
		AuthorRole:       models.ContactAuthorAdmin,
		AuthorDiscordID:  authorDiscordID,
		AuthorName:       authorName,
		Body:             replyText,
		SentViaDM:        true,
	}

	portalURL := strings.TrimRight(auth.RequestBaseURL(r, h.BaseURL), "/")
	if dmSent, dmErr := h.notifyUserAdminReply(msg, reply, 0, portalURL); !dmSent {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("Could not deliver Discord DM: %s", dmErr))
		return
	}

	nextStatus := models.ContactStatusRead
	if body.MarkResolved == nil || *body.MarkResolved {
		nextStatus = models.ContactStatusResolved
	}

	msg.LastReplyText = replyText
	msg.LastRepliedAt = &now
	msg.LastMessageAt = &now
	msg.LastMessageBy = models.ContactAuthorAdmin
	msg.Status = nextStatus
	msg.AdminUnread = false
	msg.UserUnread = true

	err = h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&reply).Error; err != nil {
			return err
		}
		return tx.Model(&models.ContactMessage{}).Where("id = ?", msg.ID).Updates(map[string]interface{}{
			"last_reply_text": replyText,
			"last_replied_at": &now,
			"last_message_at": &now,
			"last_message_by": models.ContactAuthorAdmin,
			"status":          nextStatus,
			"admin_unread":    false,
			"user_unread":     true,
		}).Error
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DM was sent, but failed saving reply log")
		return
	}

	aggs := h.loadTicketAggregateCounts([]uint{msg.ID})
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":      true,
		"message": toContactDTO(msg, aggs.Replies[msg.ID], aggs.Attachments[msg.ID]),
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

	var rowsAffected int64
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		// Hard-delete attachment blobs immediately to reclaim MySQL storage.
		if err := tx.Unscoped().Where("contact_message_id = ?", id).Delete(&models.ContactAttachment{}).Error; err != nil {
			return err
		}
		if err := tx.Where("contact_message_id = ?", id).Delete(&models.ContactReply{}).Error; err != nil {
			return err
		}
		res := tx.Delete(&models.ContactMessage{}, id)
		rowsAffected = res.RowsAffected
		return res.Error
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed deleting contact message")
		return
	}
	if rowsAffected == 0 {
		writeError(w, http.StatusNotFound, "Contact message not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
