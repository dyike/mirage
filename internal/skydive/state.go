package skydive

// State is a copy of the live captions. No image or audio belongs to the UI.
type State struct {
	Status, Question, Answer string
	Command                  *Command
	Step                     *Step
}
