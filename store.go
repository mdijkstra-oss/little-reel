package main

import (
	"database/sql"
	"errors"
	"fmt"

	_ "modernc.org/sqlite"
)

const schemaVersion = 1

type Store struct{ db *sql.DB }

type Channel struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Icon  string `json:"icon"`
	Count int    `json:"count"`
}

func OpenStore(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
CREATE TABLE IF NOT EXISTS channels (
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, icon_video TEXT);
CREATE TABLE IF NOT EXISTS videos (
  id TEXT PRIMARY KEY, title TEXT NOT NULL, channel TEXT NOT NULL DEFAULT '', duration INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS channel_videos (
  channel_id INTEGER NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
  video_id TEXT NOT NULL REFERENCES videos(id),
  position INTEGER NOT NULL,
  PRIMARY KEY (channel_id, video_id));`)
	if err != nil {
		return nil, err
	}
	// Bumped when a change to the tables needs an upgrade step that existing databases must go through.
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return nil, err
	}
	if v > schemaVersion {
		return nil, fmt.Errorf("this database was made by a newer Little Reel (schema %d, this one knows %d)", v, schemaVersion)
	}
	if v < schemaVersion {
		_, err = db.Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion))
	}
	return &Store{db}, err
}

func (s *Store) Channels() ([]Channel, error) {
	rows, err := s.db.Query(`
SELECT c.id, c.name,
  COALESCE((SELECT video_id FROM channel_videos WHERE channel_id = c.id AND video_id = c.icon_video), (SELECT video_id FROM channel_videos WHERE channel_id = c.id ORDER BY position LIMIT 1), ''),
  (SELECT COUNT(*) FROM channel_videos WHERE channel_id = c.id)
FROM channels c ORDER BY c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := []Channel{}
	for rows.Next() {
		var c Channel
		if err := rows.Scan(&c.ID, &c.Name, &c.Icon, &c.Count); err != nil {
			return nil, err
		}
		res = append(res, c)
	}
	return res, rows.Err()
}

func (s *Store) CreateChannel(name string) (int64, error) {
	r, err := s.db.Exec("INSERT INTO channels (name) VALUES (?)", name)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

func (s *Store) UpdateChannel(id int64, name, icon *string) error {
	if name != nil {
		if _, err := s.db.Exec("UPDATE channels SET name = ? WHERE id = ?", *name, id); err != nil {
			return err
		}
	}
	if icon != nil {
		var n int
		s.db.QueryRow("SELECT COUNT(*) FROM videos WHERE id = ?", *icon).Scan(&n)
		if n == 0 {
			return errors.New("icon must be a video already in the library")
		}
		if _, err := s.db.Exec("UPDATE channels SET icon_video = ? WHERE id = ?", *icon, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) DeleteChannel(id int64) error {
	_, err := s.db.Exec("DELETE FROM channels WHERE id = ?", id)
	return err
}

// DeleteEmptyChannels discards playlists with no videos; they only exist while being edited.
func (s *Store) DeleteEmptyChannels() (int64, error) {
	r, err := s.db.Exec("DELETE FROM channels WHERE id NOT IN (SELECT channel_id FROM channel_videos)")
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

// DeleteChannelIfEmpty removes the playlist only when it has no videos (a safe way to discard an abandoned one).
func (s *Store) DeleteChannelIfEmpty(id int64) (int64, error) {
	r, err := s.db.Exec("DELETE FROM channels WHERE id = ? AND id NOT IN (SELECT channel_id FROM channel_videos)", id)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

func (s *Store) Videos(channel int64) ([]Entry, error) {
	rows, err := s.db.Query(`
SELECT v.id, v.title, v.channel, v.duration FROM channel_videos cv JOIN videos v ON v.id = cv.video_id
WHERE cv.channel_id = ? ORDER BY cv.position`, channel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := []Entry{}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.Title, &e.Channel, &e.Duration); err != nil {
			return nil, err
		}
		res = append(res, e)
	}
	return res, rows.Err()
}

func (s *Store) VideoIDs() ([]string, error) {
	rows, err := s.db.Query("SELECT id FROM videos")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) Duration(id string) int {
	var d int
	s.db.QueryRow("SELECT duration FROM videos WHERE id = ?", id).Scan(&d)
	return d
}

func (s *Store) AddVideo(channel int64, e Entry) (bool, error) {
	if _, err := s.db.Exec(`INSERT INTO videos (id, title, channel, duration) VALUES (?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET title = excluded.title`, e.ID, e.Title, e.Channel, e.Duration); err != nil {
		return false, err
	}
	r, err := s.db.Exec(`INSERT OR IGNORE INTO channel_videos (channel_id, video_id, position)
VALUES (?, ?, COALESCE((SELECT MAX(position) FROM channel_videos WHERE channel_id = ?), 0) + 1)`, channel, e.ID, channel)
	if err != nil {
		return false, err
	}
	n, _ := r.RowsAffected()
	return n > 0, nil
}

// SetOrder gives the listed videos positions 1..n in the given order.
func (s *Store) SetOrder(channel int64, ids []string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, id := range ids {
		if _, err := tx.Exec("UPDATE channel_videos SET position = ? WHERE channel_id = ? AND video_id = ?", i+1, channel, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) RemoveVideo(channel int64, video string) error {
	_, err := s.db.Exec("DELETE FROM channel_videos WHERE channel_id = ? AND video_id = ?", channel, video)
	return err
}
