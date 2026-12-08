package main

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

const sampleNote = "power-rule"
const sampleAssignment = "calculus-practice"

func (a *app) seed() error {
	const password = "CampusDemo26!"
	return a.seedClassroom([]fixtureUser{
		{"class-a", "高等数学 · A 班", "teacher", "林老师", "teacher", password},
		{"class-a", "高等数学 · A 班", "student", "小林", "student", password},
		{"class-b", "高等数学 · B 班", "teacher-b", "周老师", "teacher", password},
		{"class-b", "高等数学 · B 班", "student-b", "小周", "student", password},
	}, false)
}

type fixtureUser struct{ group, class, user, name, role, password string }

func (a *app) seedClassroom(people []fixtureUser, enableMCP bool) error {
	for _, person := range people {
		var id string
		err := a.db.QueryRow("SELECT id FROM users WHERE username=?", person.user).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			err = provision(a.db, person.group, person.class, person.user, person.name, person.role, person.password)
		}
		if err != nil {
			return err
		}
	}
	var found string
	err := a.db.QueryRow("SELECT id FROM notes WHERE id=?", sampleNote).Scan(&found)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	ctx := context.Background()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	for _, n := range []struct{ id, group, title, body string }{
		{sampleNote, "class-a", "导数与求导法则", "幂函数求导时，先把原指数乘到前面，再让指数减一。对于 x 的正整数 n 次幂，导数为 n·x^(n−1)。求和时逐项求导，常数项的导数为零。\n\n常见错误：只把指数减一，却漏掉原指数这个系数。做完后可用一个简单数值核对量级。"},
		{"chain-rule", "class-a", "复合函数与链式法则", "先识别外层函数和内层函数。对外层求导时保留内层表达式，随后乘以内层导数。遇到平方根时可先改写成分数幂。"},
		{"limits", "class-a", "极限与连续性", "判断分段函数在一点是否连续，依次检查该点函数值、左右极限，以及它们是否相等。出现 0/0 时，可尝试因式分解、约分和有理化。"},
		{"class-b-paper", "class-b", "B 班 · 曲率补充讲义", "曲率描述曲线方向变化的快慢。这里的课后作业和讲义仅供 B 班同学查看。"},
	} {
		if _, err = tx.ExecContext(ctx, "INSERT INTO notes (id,class_id,title,content,created) VALUES (?,?,?,?,?)", n.id, n.group, n.title, n.body, now); err != nil {
			return err
		}
		for _, c := range split(n.body) {
			if _, err = tx.ExecContext(ctx, "INSERT INTO chunks (id,note_id,part,content) VALUES (?,?,?,?)", c.id, n.id, c.part, c.content); err != nil {
				return err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO assignments (id,class_id,title,body,rubric,topic,due,created) VALUES (?,?,?,?,?,?,?,?)`,
		sampleAssignment, "class-a", "导数基础练习", "求 f(x) = x³ + 2x + 4 的导数，并简述使用的求导规则。",
		"3x^2+2", "幂函数求导", now+86400*14, now); err != nil {
		return err
	}
	if enableMCP {
		if _, err = tx.ExecContext(ctx, "UPDATE assistants SET mcp_enabled=1,tools=? WHERE class_id IN (?,?)", hintTool+","+reviewTool, "class-a", "class-b"); err != nil {
			return err
		}
	}
	return tx.Commit()
}
