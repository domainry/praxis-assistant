package recording

import "errors"

const (
	DeleteContact               = "contact.delete_profile"
	AdvanceContactDeletion      = "contact_deletion.advance"
	ContactDeletionObject       = "contact_deletion"
	ReadContactDeletion         = "contact_deletion.read"
	ContactDeletionAudit        = "recorder.contact_deletion_requested"
	AdvanceContactDeletionAudit = "recorder.contact_deletion_advanced"
	FieldContactID              = "contact_id"
	FieldDeletionContact        = "source_contact_id"
	CodeContactDeletionConfirm  = "recorder.contact_deletion_confirmation_required"
)

var ErrContactDeletionConfirm = errors.New("请确认永久删除联系人。")

type ContactDeletionRequest struct {
	ContactID     string `json:"contact_id"`
	Confirm       bool   `json:"confirm"`
	RetrySequence int64  `json:"retry_sequence,omitempty"`
}

type ContactDeletionReceipt struct {
	ContactID string `json:"contact_id"`
	Status    string `json:"status"`
}

type ContactDeletionState struct {
	ID, ContactID  string
	Step, Sequence int64
	Complete       bool
}

func (s ContactDeletionState) Receipt() ContactDeletionReceipt {
	status := string(Deleting)
	if s.Complete {
		status = DeletionComplete
	}
	return ContactDeletionReceipt{ContactID: s.ContactID, Status: status}
}
