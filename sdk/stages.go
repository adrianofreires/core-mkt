package sdk

// Stages divides the records inside another one, such as the tasks of a project, into steps that come one after
// the other, each with its own dates and color. The Core draws them in the open tab of the record: as columns, as a
// list, and on a timeline.
//
// The record needs the actions [StageSave], [StageMove], and [StageDelete], and the records inside it need the
// field [StageField], through which the Core puts one in another stage.
type Stages struct {
	// Kind is that of the records inside: [Resource.Kind].
	Kind string  `json:"-"`
	List []Stage `json:"list"`
	// Cards are the records, without those inside them. Group is the ID of a stage, or empty.
	Cards []Card `json:"cards"`
	// More counts the cards that did not fit.
	More  int    `json:"more"`
	Today string `json:"today"`
	// Start and Due are those of the whole record, or empty.
	Start string `json:"start,omitempty"`
	Due   string `json:"due,omitempty"`
	Max   int    `json:"max"`
	// Can reports that the person may change the stages, and what is in each one.
	Can bool `json:"can"`
	// Quick names an action of the record that creates one inside a stage, from the values "name" and
	// [StageField].
	Quick string `json:"quick,omitempty"`
}

// Stage is one step. Name, About, and Color are what someone wrote and chose.
type Stage struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	About string `json:"about,omitempty"`
	Color string `json:"color"`
	Start string `json:"start,omitempty"`
	Due   string `json:"due,omitempty"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
	// Late is how many days ago it was due, while something in it is open.
	Late int `json:"late,omitzero"`
	// Over counts the open records that are due after it.
	Over int `json:"over,omitzero"`
	// Planned is the estimate of what is in it, and Spent the time that it took, both in minutes. The Core
	// fills in Spent when every card fits.
	Planned int64  `json:"planned"`
	Spent   *int64 `json:"spent,omitempty"`
}

const (
	// StageField is the field of a record that has the ID of its stage.
	StageField = "stage"
	// StageSave creates a stage, or changes the one of the value "id", with the values "name", "about",
	// "color", "start", and "due".
	StageSave = "stage_save"
	// StageMove puts the stage of the value "id" in the place "to", from 0.
	StageMove = "stage_move"
	// StageDelete deletes the stage of the value "id", and leaves what it has in the stage "to", or in none.
	StageDelete = "stage_delete"
)
