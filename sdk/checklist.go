package sdk

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// Checklist is a list of what nobody may forget.
type Checklist struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Items []ChecklistItem `json:"items"`
}

// ChecklistItem is a line of a checklist. By is the name of who did it, or empty.
type ChecklistItem struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	About string `json:"about,omitempty"`
	By    string `json:"by,omitempty"`
}

const (
	maxChecklists     = 20
	maxChecklistItems = 200 // Of one checklist, and of one change.
	maxChecklistName  = 80
	maxChecklistText  = 200
	maxChecklistAbout = 2000
)

// ErrChecklist refuses a checklist or a change to one. The screen does not send such a thing.
var ErrChecklist = &FieldError{Field: "checklist", Key: "core.form.checklist"}

// ChecklistOp is what a [ChecklistChange] does.
type ChecklistOp string

const (
	ListAdd     ChecklistOp = "list_add"     // List and Name.
	ListRename  ChecklistOp = "list_rename"  // List and Name.
	ListRemove  ChecklistOp = "list_remove"  // List.
	ListRestore ChecklistOp = "list_restore" // List.
	ItemAdd     ChecklistOp = "item_add"     // List, and the ID and the Text of each of Items.
	ItemEdit    ChecklistOp = "item_edit"    // Item, Text, and About.
	ItemCheck   ChecklistOp = "item_check"   // Item and On.
	ItemMove    ChecklistOp = "item_move"    // Item, and the Item that it comes Before, or none for the end.
	ItemRemove  ChecklistOp = "item_remove"  // Item.
	ItemRestore ChecklistOp = "item_restore" // Item.
)

// ChecklistChange is one change to the checklists of a record. The browser chooses the IDs of what it
// adds, so that the person goes on without waiting.
type ChecklistChange struct {
	Op     ChecklistOp     `json:"op"`
	List   string          `json:"list"`
	Name   string          `json:"name"`
	Items  []ChecklistItem `json:"items"`
	Item   string          `json:"item"`
	Before string          `json:"before"`
	Text   string          `json:"text"`
	About  string          `json:"about"`
	On     bool            `json:"on"`
}

// ReadChecklistChange reads the value "change" that the action of a [PanelChecklists] receives.
func ReadChecklistChange(values Values) (c ChecklistChange, err error) {
	if json.Unmarshal([]byte(values.Get("change")), &c) != nil {
		return c, ErrChecklist
	}
	switch c.Op {
	case ListAdd, ListRename:
		if !IsID(c.List) || !short(&c.Name, maxChecklistName) {
			return c, ErrChecklist
		}
	case ListRemove, ListRestore:
		if !IsID(c.List) {
			return c, ErrChecklist
		}
	case ItemAdd:
		if !IsID(c.List) || len(c.Items) == 0 || len(c.Items) > maxChecklistItems {
			return c, ErrChecklist
		}
		for i := range c.Items {
			c.Items[i].By = "" // A new item is not done.
			if !IsID(c.Items[i].ID) || !short(&c.Items[i].Text, maxChecklistText) {
				return c, ErrChecklist
			}
		}
	case ItemEdit:
		if !IsID(c.Item) || !short(&c.Text, maxChecklistText) || !about(&c.About) {
			return c, ErrChecklist
		}
	case ItemMove:
		if !IsID(c.Item) || c.Before != "" && !IsID(c.Before) {
			return c, ErrChecklist
		}
	case ItemCheck, ItemRemove, ItemRestore:
		if !IsID(c.Item) {
			return c, ErrChecklist
		}
	default:
		return c, ErrChecklist
	}

	return c, nil
}

// Checklists returns the value of a FieldChecklists. The IDs in it mean nothing, and By only says that an
// item is done, in an [Import].
func (v Values) Checklists(name string) (lists []Checklist, err error) {
	value := v.Get(name)
	if value == "" {
		return nil, nil
	}
	if json.Unmarshal([]byte(value), &lists) != nil || len(lists) > maxChecklists {
		return nil, ErrChecklist
	}
	for i := range lists {
		if !short(&lists[i].Name, maxChecklistName) || len(lists[i].Items) > maxChecklistItems {
			return nil, ErrChecklist
		}
		for j := range lists[i].Items {
			if item := &lists[i].Items[j]; !short(&item.Text, maxChecklistText) || !about(&item.About) {
				return nil, ErrChecklist
			}
		}
	}

	return lists, nil
}

// short trims a text and reports that it is neither empty nor longer than a line should be.
func short(text *string, longest int) bool {
	*text = strings.TrimSpace(strings.ReplaceAll(*text, "\x00", ""))

	return *text != "" && utf8.RuneCountInString(*text) <= longest
}

func about(text *string) bool {
	*text = strings.TrimSpace(strings.ReplaceAll(*text, "\x00", ""))

	return utf8.RuneCountInString(*text) <= maxChecklistAbout
}
