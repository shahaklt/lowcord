package main

// Only the fields lowcord uses. encoding/json skips everything else without
// allocating for it, which keeps the (multi-MB) READY parse cheap.

type User struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	GlobalName string `json:"global_name"`
}

func (u User) Name() string {
	if u.GlobalName != "" {
		return u.GlobalName
	}
	return u.Username
}

type Overwrite struct {
	ID    string `json:"id"`
	Type  int    `json:"type"` // 0 role, 1 member
	Allow string `json:"allow"`
	Deny  string `json:"deny"`
}

type Channel struct {
	ID            string      `json:"id"`
	Type          int         `json:"type"`
	GuildID       string      `json:"guild_id"`
	Name          string      `json:"name"`
	ParentID      string      `json:"parent_id"`
	Position      int         `json:"position"`
	LastMessageID string      `json:"last_message_id"`
	Overwrites    []Overwrite `json:"permission_overwrites"`
	Recipients    []User      `json:"recipients"`
	RecipientIDs  []string    `json:"recipient_ids"`
}

type Role struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Permissions string `json:"permissions"`
}

type Guild struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	OwnerID     string    `json:"owner_id"`
	Unavailable bool      `json:"unavailable"`
	Channels    []Channel `json:"channels"`
	Roles       []Role    `json:"roles"`
	Properties  *struct {
		Name    string `json:"name"`
		OwnerID string `json:"owner_id"`
	} `json:"properties"`
	Members []Member `json:"members"`
}

type Member struct {
	UserID string   `json:"user_id"`
	User   *User    `json:"user"`
	Roles  []string `json:"roles"`
	Nick   string   `json:"nick"`
}

type Ready struct {
	User             User       `json:"user"`
	SessionID        string     `json:"session_id"`
	ResumeGatewayURL string     `json:"resume_gateway_url"`
	Guilds           []Guild    `json:"guilds"`
	PrivateChannels  []Channel  `json:"private_channels"`
	Users            []User     `json:"users"`
	MergedMembers    [][]Member `json:"merged_members"`
}

type Message struct {
	ID          string  `json:"id"`
	ChannelID   string  `json:"channel_id"`
	GuildID     string  `json:"guild_id"`
	Type        int     `json:"type"`
	Author      User    `json:"author"`
	Member      *Member `json:"member"`
	Content     string  `json:"content"`
	Timestamp   string  `json:"timestamp"`
	Mentions    []User  `json:"mentions"`
	Attachments []struct {
		Filename string `json:"filename"`
		URL      string `json:"url"`
	} `json:"attachments"`
	Embeds []struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		URL         string `json:"url"`
	} `json:"embeds"`
	Stickers []struct {
		Name string `json:"name"`
	} `json:"sticker_items"`
	Referenced *Message `json:"referenced_message"`
}
