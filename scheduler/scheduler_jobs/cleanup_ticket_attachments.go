package scheduler_jobs

import (
	"log"
	"perfectOddsBot/models"
	"time"

	"gorm.io/gorm"
)

const resolvedTicketAttachmentRetentionDays = 90

// CleanupResolvedTicketAttachments hard-deletes stored image blobs on resolved support
// tickets whose latest activity is older than 90 days to reclaim MySQL storage.
func CleanupResolvedTicketAttachments(db *gorm.DB) error {
	if db == nil {
		return nil
	}

	cutoff := time.Now().UTC().AddDate(0, 0, -resolvedTicketAttachmentRetentionDays)
	result := db.Unscoped().
		Where(
			"contact_message_id IN (SELECT id FROM contact_messages WHERE status = ? AND COALESCE(last_message_at, updated_at) < ?)",
			models.ContactStatusResolved,
			cutoff,
		).
		Delete(&models.ContactAttachment{})
	if result.Error != nil {
		log.Printf("Error cleaning up old resolved ticket attachments: %v", result.Error)
		return result.Error
	}
	if result.RowsAffected > 0 {
		log.Printf("Pruned %d attachment(s) from resolved tickets older than %d days.", result.RowsAffected, resolvedTicketAttachmentRetentionDays)
	}
	return nil
}
