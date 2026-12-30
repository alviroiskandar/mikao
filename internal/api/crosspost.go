package api

import (
	"mikao/internal/service"
)

// CrossPostResult is what became of a cross post on one account.
type CrossPostResult struct {
	// Connection is the id of the account.
	Connection string               `json:"connection"`
	Account    string               `json:"account"`
	Outcome    service.CrossOutcome `json:"outcome"`
	// NoteID is that of a posted one.
	NoteID string `json:"noteId"`
	// Warning says for people what the server has changed about who can see
	// the note, or is empty.
	Warning string `json:"warning"`
	// Hints say for people what the server would show in another way than the
	// author may think.
	Hints []string `json:"hints"`
	// Signs has two or three words for each of the hints, in their order.
	Signs     []string       `json:"signs"`
	Scheduled *ScheduledPost `json:"scheduled"`
	// Problem is why it was not posted, or why that is not known, or null.
	Problem *CrossPostProblem `json:"problem"`
}

// CrossPostProblem says what stands in the way for one account.
type CrossPostProblem struct {
	// Code is that of an error of the JSON API. The command line leaves it out.
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
}

// CrossPostResults has one for each account.
type CrossPostResults struct {
	Results []CrossPostResult `json:"results"`
}

// NewCrossPostResults presents results. explain describes the error of one.
func NewCrossPostResults(results []service.CrossResult, explain func(service.Connection, error) CrossPostProblem) CrossPostResults {
	list := CrossPostResults{Results: []CrossPostResult{}}
	for _, r := range results {
		one := CrossPostResult{
			Connection: r.Connection.ID.String(), Account: r.Connection.Address(), Outcome: r.Outcome,
			NoteID: r.Posted.ID, Warning: r.Posted.Warning, Hints: []string{}, Signs: []string{},
		}
		for _, w := range r.Warnings {
			one.Hints, one.Signs = append(one.Hints, w.Text), append(one.Signs, w.Sign)
		}
		if r.Scheduled != nil {
			p := NewScheduledPost(r.Connection, *r.Scheduled)
			one.Scheduled = &p
		}
		if r.Err != nil {
			problem := explain(r.Connection, r.Err)
			one.Problem = &problem
		}
		list.Results = append(list.Results, one)
	}
	return list
}

// AccountSet is a saved choice of accounts.
type AccountSet struct {
	ID       string              `json:"id"`
	Name     string              `json:"name"`
	Accounts []AccountSetAccount `json:"accounts"`
	// Missing counts those that were removed since it was saved.
	Missing int `json:"missing"`
}

// AccountSetAccount is an account in a set.
type AccountSetAccount struct {
	Connection string                  `json:"connection"`
	Account    string                  `json:"account"`
	State      service.ConnectionState `json:"state"`
}

// NewAccountSet presents a saved choice of accounts.
func NewAccountSet(set service.AccountSet) AccountSet {
	result := AccountSet{ID: set.ID.String(), Name: set.Name, Missing: set.Missing, Accounts: []AccountSetAccount{}}
	for _, c := range set.Accounts {
		result.Accounts = append(result.Accounts, AccountSetAccount{c.ID.String(), c.Address(), c.State})
	}
	return result
}

// AccountSets are those of a user.
type AccountSets struct {
	Items []AccountSet `json:"items"`
}

// NewAccountSets presents the saved choices of a user.
func NewAccountSets(sets []service.AccountSet) AccountSets {
	list := AccountSets{Items: []AccountSet{}}
	for _, set := range sets {
		list.Items = append(list.Items, NewAccountSet(set))
	}
	return list
}
