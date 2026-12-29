package api

import "mikao/internal/service"

// NoteCopies are notes that accounts of the user have written.
type NoteCopies struct {
	// Items begins with the original of the note that was asked about.
	Items []NoteCopy `json:"items"`
}

// NoteCopy is a note as the account has it that has written it.
type NoteCopy struct {
	// Connection is the id of the account.
	Connection string `json:"connection"`
	Account    string `json:"account"`
	ID         string `json:"id"`
	// Note is null if the server does not describe it in a way that can be
	// shown.
	Note *Note `json:"note"`
}

// NewNoteCopies presents notes that accounts of the user have written.
func NewNoteCopies(copies []service.NoteCopy) NoteCopies {
	list := NoteCopies{Items: []NoteCopy{}}
	for _, c := range copies {
		list.Items = append(list.Items, NoteCopy{
			Connection: c.Connection.ID.String(), Account: c.Connection.Address(), ID: c.ID, Note: optionalNote(c.Note),
		})
	}
	return list
}

// Deletions says what became of deleting several notes.
type Deletions struct {
	Results []Deletion `json:"results"`
}

// Deletion is what became of deleting one note.
type Deletion struct {
	Connection string                  `json:"connection"`
	Account    string                  `json:"account"`
	ID         string                  `json:"id"`
	Outcome    service.DeletionOutcome `json:"outcome"`
	// Problem is why it was not deleted, or why that is not known, or null.
	Problem *CrossPostProblem `json:"problem"`
}

// NewDeletions presents results. explain describes the error of one.
func NewDeletions(results []service.Deletion, explain func(service.Connection, error) CrossPostProblem) Deletions {
	list := Deletions{Results: []Deletion{}}
	for _, r := range results {
		one := Deletion{Connection: r.Connection.ID.String(), Account: r.Connection.Address(), ID: r.ID, Outcome: r.Outcome}
		if r.Err != nil {
			problem := explain(r.Connection, r.Err)
			one.Problem = &problem
		}
		list.Results = append(list.Results, one)
	}
	return list
}
