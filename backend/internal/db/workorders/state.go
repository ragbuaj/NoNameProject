package workorders

import "slices"

// Status is the lifecycle state of a work order.
type Status string

const (
	StatusDraft            Status = "DRAFT"
	StatusMenungguApproval Status = "MENUNGGU_APPROVAL"
	StatusDisetujui        Status = "DISETUJUI"
	StatusDijadwalkan      Status = "DIJADWALKAN"
	StatusDikerjakan       Status = "DIKERJAKAN"
	StatusDitunda          Status = "DITUNDA"
	StatusSelesai          Status = "SELESAI"
	StatusDitutup          Status = "DITUTUP"
)

// Valid reports whether s is a known work order status.
func (s Status) Valid() bool {
	switch s {
	case StatusDraft, StatusMenungguApproval, StatusDisetujui, StatusDijadwalkan,
		StatusDikerjakan, StatusDitunda, StatusSelesai, StatusDitutup:
		return true
	default:
		return false
	}
}

var allowedTransitions = map[Status][]Status{
	StatusDraft:            {StatusMenungguApproval},
	StatusMenungguApproval: {StatusDisetujui, StatusDraft},
	StatusDisetujui:        {StatusDijadwalkan, StatusMenungguApproval},
	StatusDijadwalkan:      {StatusDikerjakan, StatusMenungguApproval},
	StatusDikerjakan:       {StatusSelesai, StatusDitunda},
	StatusDitunda:          {StatusDikerjakan},
	StatusSelesai:          {StatusDitutup},
	StatusDitutup:          nil,
}

// CanTransition reports whether moving directly from `from` to `to` is allowed.
func CanTransition(from, to Status) bool {
	return slices.Contains(allowedTransitions[from], to)
}

// AllowedTransitions returns a copy of the statuses reachable from `from`.
func AllowedTransitions(from Status) []Status {
	next := allowedTransitions[from]
	if len(next) == 0 {
		return []Status{}
	}
	out := make([]Status, len(next))
	copy(out, next)
	return out
}

// RetroactiveStatus is the retroactive approval state for emergency work orders.
type RetroactiveStatus string

const (
	RetroRequired RetroactiveStatus = "REQUIRED"
	RetroPending  RetroactiveStatus = "PENDING"
	RetroApproved RetroactiveStatus = "APPROVED"
	RetroRejected RetroactiveStatus = "REJECTED"
)

// Valid reports whether r is a known retroactive approval status.
func (r RetroactiveStatus) Valid() bool {
	switch r {
	case RetroRequired, RetroPending, RetroApproved, RetroRejected:
		return true
	default:
		return false
	}
}
