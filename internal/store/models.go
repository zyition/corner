package store

// Post is a row of `posts` as the rest of the program sees it.
//
// Presentation concerns (hashid, padding class, humanized time) are added by
// the web layer: this struct must not grow them.
type Post struct {
	ID        int64
	Body      string
	Nick      string // "" when the column is NULL
	Lang      string // "zh" | "en"
	Likes     int
	CreatedAt int64 // unix seconds
}

// Feedback is a row of `feedback`. Read by the admin surface only.
type Feedback struct {
	ID        int64
	Body      string
	Contact   string // "" when the column is NULL
	CreatedAt int64
}
