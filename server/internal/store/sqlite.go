package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/anthropics/wagent/internal/model"

	_ "modernc.org/sqlite"
)

// Store provides data access backed by SQLite.
type Store struct {
	db *sql.DB
}

// New opens a SQLite database and runs migrations.
func New(dbPath string) (*Store, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// Enable WAL mode for better concurrent read performance.
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		db.Close()
		return nil, fmt.Errorf("enable WAL: %w", err)
	}
	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		db.Close()
		return nil, fmt.Errorf("enable foreign keys: %w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

// DB returns the underlying *sql.DB for advanced queries.
func (s *Store) DB() *sql.DB {
	return s.db
}

func (s *Store) migrate() error {
	migrations := []string{
		`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			email TEXT UNIQUE NOT NULL,
			name TEXT,
			avatar_url TEXT,
			role TEXT DEFAULT 'user',
			created_at INTEGER
		)`,
		`CREATE TABLE IF NOT EXISTS channels (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			agent_config TEXT,
			owner_id TEXT REFERENCES users(id),
			created_at INTEGER
		)`,
		`CREATE TABLE IF NOT EXISTS channel_members (
			channel_id TEXT REFERENCES channels(id) ON DELETE CASCADE,
			user_id TEXT REFERENCES users(id) ON DELETE CASCADE,
			role TEXT DEFAULT 'member',
			PRIMARY KEY (channel_id, user_id)
		)`,
		`CREATE TABLE IF NOT EXISTS messages (
			id TEXT PRIMARY KEY,
			channel_id TEXT REFERENCES channels(id) ON DELETE CASCADE,
			sender TEXT NOT NULL,
			content_type TEXT NOT NULL,
			content TEXT NOT NULL,
			created_at INTEGER
		)`,
		`CREATE INDEX IF NOT EXISTS idx_messages_channel ON messages(channel_id, created_at)`,
		`CREATE TABLE IF NOT EXISTS file_permissions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id TEXT REFERENCES users(id) ON DELETE CASCADE,
			path_prefix TEXT NOT NULL,
			actions TEXT NOT NULL
		)`,
	}
	for _, m := range migrations {
		if _, err := s.db.Exec(m); err != nil {
			return fmt.Errorf("exec migration: %w", err)
		}
	}
	return nil
}

// --- Users ---

func (s *Store) UpsertUser(ctx context.Context, u *model.User) error {
	if u.CreatedAt == 0 {
		u.CreatedAt = time.Now().Unix()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO users (id, email, name, avatar_url, role, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		   email=excluded.email, name=excluded.name,
		   avatar_url=excluded.avatar_url`,
		u.ID, u.Email, u.Name, u.AvatarURL, u.Role, u.CreatedAt,
	)
	return err
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (*model.User, error) {
	var u model.User
	err := s.db.QueryRowContext(ctx,
		`SELECT id, email, name, avatar_url, role, created_at FROM users WHERE email = ?`, email,
	).Scan(&u.ID, &u.Email, &u.Name, &u.AvatarURL, &u.Role, &u.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &u, err
}

func (s *Store) GetUser(ctx context.Context, id string) (*model.User, error) {
	var u model.User
	err := s.db.QueryRowContext(ctx,
		`SELECT id, email, name, avatar_url, role, created_at FROM users WHERE id = ?`, id,
	).Scan(&u.ID, &u.Email, &u.Name, &u.AvatarURL, &u.Role, &u.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &u, err
}

// --- Channels ---

func (s *Store) CreateChannel(ctx context.Context, ch *model.Channel) error {
	if ch.CreatedAt == 0 {
		ch.CreatedAt = time.Now().Unix()
	}
	agentJSON, _ := json.Marshal(ch.AgentConfig)
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO channels (id, name, agent_config, owner_id, created_at) VALUES (?, ?, ?, ?, ?)`,
		ch.ID, ch.Name, string(agentJSON), ch.OwnerID, ch.CreatedAt,
	)
	return err
}

func (s *Store) GetChannel(ctx context.Context, id string) (*model.Channel, error) {
	var ch model.Channel
	var agentJSON sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, agent_config, owner_id, created_at FROM channels WHERE id = ?`, id,
	).Scan(&ch.ID, &ch.Name, &agentJSON, &ch.OwnerID, &ch.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if agentJSON.Valid && agentJSON.String != "" {
		var ac model.AgentConfig
		json.Unmarshal([]byte(agentJSON.String), &ac)
		ch.AgentConfig = &ac
	}
	return &ch, nil
}

func (s *Store) ListUserChannels(ctx context.Context, userID string) ([]*model.Channel, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT c.id, c.name, c.agent_config, c.owner_id, c.created_at
		 FROM channels c
		 JOIN channel_members cm ON cm.channel_id = c.id
		 WHERE cm.user_id = ?
		 ORDER BY c.created_at DESC`, userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var channels []*model.Channel
	for rows.Next() {
		var ch model.Channel
		var agentJSON sql.NullString
		if err := rows.Scan(&ch.ID, &ch.Name, &agentJSON, &ch.OwnerID, &ch.CreatedAt); err != nil {
			return nil, err
		}
		if agentJSON.Valid && agentJSON.String != "" {
			var ac model.AgentConfig
			json.Unmarshal([]byte(agentJSON.String), &ac)
			ch.AgentConfig = &ac
		}
		channels = append(channels, &ch)
	}
	return channels, rows.Err()
}

func (s *Store) AddChannelMember(ctx context.Context, channelID, userID, role string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO channel_members (channel_id, user_id, role) VALUES (?, ?, ?)`,
		channelID, userID, role,
	)
	return err
}

func (s *Store) GetChannelMember(ctx context.Context, channelID, userID string) (*model.ChannelMember, error) {
	var cm model.ChannelMember
	err := s.db.QueryRowContext(ctx,
		`SELECT channel_id, user_id, role FROM channel_members WHERE channel_id = ? AND user_id = ?`,
		channelID, userID,
	).Scan(&cm.ChannelID, &cm.UserID, &cm.Role)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &cm, err
}

func (s *Store) ListChannelMembers(ctx context.Context, channelID string) ([]*model.ChannelMember, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT channel_id, user_id, role FROM channel_members WHERE channel_id = ?`, channelID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var members []*model.ChannelMember
	for rows.Next() {
		var cm model.ChannelMember
		if err := rows.Scan(&cm.ChannelID, &cm.UserID, &cm.Role); err != nil {
			return nil, err
		}
		members = append(members, &cm)
	}
	return members, rows.Err()
}

// --- Messages ---

func (s *Store) SaveMessage(ctx context.Context, msg *model.Message) error {
	if msg.CreatedAt == 0 {
		msg.CreatedAt = time.Now().Unix()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO messages (id, channel_id, sender, content_type, content, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		msg.ID, msg.ChannelID, msg.Sender, msg.ContentType, msg.Content, msg.CreatedAt,
	)
	return err
}

func (s *Store) ListMessages(ctx context.Context, channelID string, limit, offset int) ([]*model.Message, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, channel_id, sender, content_type, content, created_at
		 FROM messages WHERE channel_id = ?
		 ORDER BY created_at DESC LIMIT ? OFFSET ?`,
		channelID, limit, offset,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var msgs []*model.Message
	for rows.Next() {
		var m model.Message
		if err := rows.Scan(&m.ID, &m.ChannelID, &m.Sender, &m.ContentType, &m.Content, &m.CreatedAt); err != nil {
			return nil, err
		}
		msgs = append(msgs, &m)
	}
	return msgs, rows.Err()
}

// --- File Permissions ---

func (s *Store) GetFilePermissions(ctx context.Context, userID string) ([]*model.FilePermission, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, user_id, path_prefix, actions FROM file_permissions WHERE user_id = ?`, userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var perms []*model.FilePermission
	for rows.Next() {
		var fp model.FilePermission
		var actionsJSON string
		if err := rows.Scan(&fp.ID, &fp.UserID, &fp.PathPrefix, &actionsJSON); err != nil {
			return nil, err
		}
		json.Unmarshal([]byte(actionsJSON), &fp.Actions)
		perms = append(perms, &fp)
	}
	return perms, rows.Err()
}
