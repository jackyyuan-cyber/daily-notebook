package gui

// NoteDrag is what dragging notes from the notes list carries: the notes'
// ids, dropped on a folder of FolderNav to move them there.
type NoteDrag struct{ IDs []string }
