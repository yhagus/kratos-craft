package biz

import "context"

// UserReader is the read side of UserRepo that user queries need.
type UserReader interface {
	Profile(context.Context, string) (Profile, error)
	ListUsers(context.Context, string, int, int) ([]Profile, int64, error)
}

// UserQueries groups the handlers of the operations that read users.
type UserQueries struct {
	Get  GetUserHandler
	List ListUsersHandler
}

// NewUserQueries builds the user query handlers on one reader.
func NewUserQueries(reader UserReader) UserQueries {
	return UserQueries{Get: GetUserHandler{Users: reader}, List: ListUsersHandler{Users: reader}}
}

// GetUser asks for the profile of the user with ID.
type GetUser struct{ ID string }

// GetUserHandler reads single users.
type GetUserHandler struct{ Users UserReader }

// Handle returns the user's profile.
func (h GetUserHandler) Handle(ctx context.Context, q GetUser) (Profile, error) {
	return h.Users.Profile(ctx, q.ID)
}

// ListUsers asks for at most Limit users matching Search, skipping the
// first Offset.
type ListUsers struct {
	Search        string
	Offset, Limit int
}

// UserPage is one page of users with the number of matching users.
type UserPage struct {
	Items []Profile
	Total int64
}

// ListUsersHandler lists users.
type ListUsersHandler struct{ Users UserReader }

// Handle returns the requested page.
func (h ListUsersHandler) Handle(ctx context.Context, q ListUsers) (UserPage, error) {
	items, total, err := h.Users.ListUsers(ctx, q.Search, q.Offset, q.Limit)
	if err != nil {
		return UserPage{}, err
	}
	return UserPage{Items: items, Total: total}, nil
}
