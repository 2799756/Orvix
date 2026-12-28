package tailbridge

type Config struct {
	Dir, Address, Token string
}

type State struct {
	Status string `json:"status"`
	Origin string `json:"origin,omitempty"`
	Login  string `json:"login,omitempty"`
}

type Event struct {
	State      *State
	URL, Error string
	Ready      bool
}

const Header = "X-Orvix-Bridge"
