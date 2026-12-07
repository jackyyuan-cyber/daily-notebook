package gui

import "daily-notebook/internal/store"

// StoreBridge is the store as the editor page sees it, bound as "Store": the
// few methods of src/db/repo.ts the document needs, under its names and
// JSON shapes (internal/store's json tags are repo.ts's field names), so the
// page's repo.ts is a thin shim over them. Every write goes through the
// store, whose change notification refreshes the window's lists.
//
// One difference: bytes (an attachment's data) cross as base64 strings,
// which the shim turns back into a Uint8Array.
type StoreBridge struct{ st *store.Store }

// GetNote is a note by id, trashed or not; null when there is none.
func (s *StoreBridge) GetNote(id string) (*store.Note, error) { return s.st.GetNote(id) }

// FindJournal is the live journal entry of a day; null when there is none.
func (s *StoreBridge) FindJournal(date string) (*store.Note, error) { return s.st.FindJournal(date) }

// EnsureJournal returns the id of a day's journal entry, creating it.
func (s *StoreBridge) EnsureJournal(date string) (string, error) { return s.st.EnsureJournal(date) }

// SaveNoteContent saves what the editor holds, with what derives from it.
func (s *StoreBridge) SaveNoteContent(id string, patch store.NoteContentPatch) error {
	return s.st.SaveNoteContent(id, patch)
}

// SetNoteTitle renames a note.
func (s *StoreBridge) SetNoteTitle(id, title string) error { return s.st.SetNoteTitle(id, title) }

// SetNotePinned pins or unpins a note.
func (s *StoreBridge) SetNotePinned(id string, pinned bool) error {
	return s.st.SetNotePinned(id, pinned)
}

// MoveNote puts a note in a folder, or in none (null).
func (s *StoreBridge) MoveNote(id string, folderId *string) error { return s.st.MoveNote(id, folderId) }

// TrashNote moves a note or journal entry to the trash.
func (s *StoreBridge) TrashNote(id string) error { return s.st.TrashNote(id) }

// RestoreNote brings a note back from the trash.
func (s *StoreBridge) RestoreNote(id string) error { return s.st.RestoreNote(id) }

// DiscardIfEmpty removes a note left with no title and no text.
func (s *StoreBridge) DiscardIfEmpty(id string) (bool, error) { return s.st.DiscardIfEmpty(id) }

// ListFolders is every live folder; the page rebuilds byId from flat.
func (s *StoreBridge) ListFolders() (*store.FolderTree, error) { return s.st.ListFolders() }

// GetShare is a note's live share; null when it has none.
func (s *StoreBridge) GetShare(noteId string) (*store.Share, error) { return s.st.GetShare(noteId) }

// SaveAttachment stores an image (data in base64) and returns its id.
func (s *StoreBridge) SaveAttachment(a store.AttachmentInput) (string, error) {
	return s.st.SaveAttachment(a)
}

// GetAttachment is a live image (data in base64); null when there is none.
func (s *StoreBridge) GetAttachment(id string) (*store.Attachment, error) {
	return s.st.GetAttachment(id)
}

// SaveMedia records a file (video, PDF, attachment) already in the media folder.
func (s *StoreBridge) SaveMedia(m store.MediaRow) error { return s.st.SaveMedia(m) }
