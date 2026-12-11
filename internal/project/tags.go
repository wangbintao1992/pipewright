package project

import (
	"context"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/huangchengsir/pipewright/internal/configstate"
)

const (
	// MaxTagsPerProject 是单项目允许的标签数上限。
	MaxTagsPerProject = 10
	// MaxTagRunes 是单个标签的字符数上限(按 Unicode 字符计,不按字节)。
	MaxTagRunes = 32
	// tagLoadChunkSize 限制 IN (...) 的参数个数,兼容 SQLite / SQL Server 的参数上限。
	tagLoadChunkSize = 400
)

// NormalizeTags 清理并校验标签列表:trim、去空、大小写不敏感去重,并执行数量/长度约束。
// 返回的标签保留用户首次输入的展示形态与顺序。
func NormalizeTags(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, raw := range in {
		tag := strings.TrimSpace(raw)
		if tag == "" {
			continue
		}
		if utf8.RuneCountInString(tag) > MaxTagRunes {
			return nil, ErrInvalidTag
		}
		for _, r := range tag {
			if unicode.IsControl(r) {
				return nil, ErrInvalidTag
			}
		}
		key := strings.ToLower(tag)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, tag)
		if len(out) > MaxTagsPerProject {
			return nil, ErrInvalidTag
		}
	}
	return out, nil
}

// NormalizeTagFilter 校验筛选标签;筛选允许为空(表示不过滤)。
func NormalizeTagFilter(in []string) ([]string, error) {
	return NormalizeTags(in)
}

func insertProjectTags(ctx context.Context, q configstate.DBTX, projectID string, tags []string, now string) error {
	for _, tag := range tags {
		if _, err := q.ExecContext(ctx,
			`INSERT INTO project_tags (project_id, tag, created_at) VALUES (?, ?, ?)`,
			projectID, tag, now,
		); err != nil {
			return err
		}
	}
	return nil
}

func replaceProjectTags(ctx context.Context, q configstate.DBTX, projectID string, tags []string, now string) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM project_tags WHERE project_id=?`, projectID); err != nil {
		return err
	}
	return insertProjectTags(ctx, q, projectID, tags, now)
}

func deleteProjectTags(ctx context.Context, q configstate.DBTX, projectID string) error {
	_, err := q.ExecContext(ctx, `DELETE FROM project_tags WHERE project_id=?`, projectID)
	return err
}

// loadProjectTags 批量读取项目标签,按 project_id 分组返回。
func loadProjectTags(ctx context.Context, q configstate.DBTX, ids []string) (map[string][]string, error) {
	out := make(map[string][]string, len(ids))
	for start := 0; start < len(ids); start += tagLoadChunkSize {
		end := start + tagLoadChunkSize
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, 0, len(chunk))
		for _, id := range chunk {
			args = append(args, id)
		}
		rows, err := q.QueryContext(ctx,
			`SELECT project_id, tag FROM project_tags WHERE project_id IN (`+placeholders+`)`,
			args...,
		)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var projectID, tag string
			if err := rows.Scan(&projectID, &tag); err != nil {
				rows.Close()
				return nil, err
			}
			out[projectID] = append(out[projectID], tag)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	for _, tags := range out {
		sort.Strings(tags)
	}
	return out, nil
}
