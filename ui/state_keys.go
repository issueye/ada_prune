package ui

import (
	"context"
	"errors"
	"strconv"
	"strings"

	gui "github.com/egoist/mygo/ui"
	"github.com/learningdog1/ada_prune/internal/admin"
	"github.com/learningdog1/ada_prune/internal/store"
)

func (s *uiState) setCredentialStatus(index int, status string) {
	rows := s.credentials
	if index < 0 || index >= len(rows) {
		return
	}
	id := rows[index].ID
	s.run("更新凭据状态", func() error {
		return s.app.Admin.SetCredentialStatus(context.Background(), id, status)
	})
}

func (s *uiState) pinCredential(index int) {
	rows := s.credentials
	if index < 0 || index >= len(rows) {
		return
	}
	id := rows[index].ID
	pinned := rows[index].Pinned
	s.run("更新固定凭据", func() error {
		if pinned {
			return s.app.Admin.PinCredential(context.Background(), 0)
		}
		return s.app.Admin.PinCredential(context.Background(), id)
	})
}

func (s *uiState) deleteCredential(index int) {
	rows := s.credentials
	if index < 0 || index >= len(rows) {
		return
	}
	id := rows[index].ID
	name := rows[index].Name
	s.confirm("删除凭据「"+name+"」？",
		"该上游密钥立即不可用；若它是路由固定的凭据，固定设置一并清除。此操作不可撤销。",
		"删除", func() {
			s.run("删除凭据", func() error {
				return s.app.Admin.DeleteCredential(context.Background(), id)
			})
		})
}

// openKeyForm resets and opens the client-key create dialog.
func (s *uiState) openKeyForm() {
	s.keyFormName = ""
	s.keyFormQuota = ""
	s.keyFormError = ""
	s.keyFormOpen = true
}

// createClientKey runs the create dialog: a name is required, the quota is an
// optional token count. On success the dialog closes and the banner on the
// keys page carries the plaintext; creating from another page (the
// dashboard's setup guide) navigates there first, so the banner is never
// minted where the user cannot see it.
func (s *uiState) createClientKey() {
	name := strings.TrimSpace(s.keyFormName)
	if name == "" {
		s.keyFormError = "请先填写密钥名称"
		return
	}
	quota := int64(0)
	if text := strings.TrimSpace(s.keyFormQuota); text != "" {
		value, err := strconv.ParseInt(text, 10, 64)
		if err != nil || value < 0 {
			s.keyFormError = "额度必须是不小于 0 的整数（token 数，留空表示不限）"
			return
		}
		quota = value
	}
	apply := func(created store.CreatedClientKey, err error) {
		if err != nil {
			s.keyFormError = err.Error()
			return
		}
		s.keyFormOpen = false
		if s.page != "/keys" {
			// Land on the keys page before setting the token: onPageChange
			// wipes createdToken for every other page.
			s.navigate("/keys")
		}
		s.createdToken = created.Token
		s.flash("已创建，请复制提示条中的明文", false)
		s.reloadQuiet()
	}
	go func() {
		created, err := s.app.Admin.CreateClientKey(context.Background(), admin.ClientKeyInput{
			Name:        name,
			QuotaTokens: quota,
		})
		if s.win == nil {
			// Headless (view tests): no render loop, apply directly.
			apply(created, err)
			return
		}
		s.win.Update(func() {
			apply(created, err)
		})
	}()
}

func (s *uiState) rotateClientKey(index int) {
	rows := s.clientKeys
	if index < 0 || index >= len(rows) {
		return
	}
	id := rows[index].ID
	name := rows[index].Name
	s.confirm("轮换密钥「"+name+"」？",
		"旧明文立即失效，正在使用它的下游工具会断开，直到把新明文填回下游配置。新明文会出现在提示条中，之后也可在行菜单中经确认复制。",
		"轮换密钥", func() {
			go func() {
				token, err := s.app.Admin.RotateClientKey(context.Background(), id)
				if s.win == nil {
					return
				}
				s.win.Update(func() {
					if err != nil {
						s.flash("轮换失败: "+err.Error(), true)
						return
					}
					s.createdToken = token
					s.flash("已轮换，旧密钥立即失效", false)
					s.reloadQuiet()
				})
			}()
		})
}

func (s *uiState) deleteClientKey(index int) {
	rows := s.clientKeys
	if index < 0 || index >= len(rows) {
		return
	}
	id := rows[index].ID
	name := rows[index].Name
	s.confirm("删除客户端密钥「"+name+"」？",
		"该密钥会立刻失效，正在使用它的下游工具将收到 401，删除后不可撤销。",
		"删除密钥", func() {
			s.run("删除密钥", func() error {
				return s.app.Admin.DeleteClientKey(context.Background(), id)
			})
		})
}

// copyClientKey asks before revealing a stored plaintext: the key is
// encrypted at rest and retrievable by design, but copying it onto the
// clipboard is a deliberate act, not a stray menu click. The confirmation
// only records the key id; view performs the reveal with that frame's
// context, because the clipboard write needs a live one.
func (s *uiState) copyClientKey(c *gui.Context, index int) {
	rows := s.clientKeys
	if index < 0 || index >= len(rows) {
		return
	}
	id, name := rows[index].ID, rows[index].Name
	s.confirm("复制密钥「"+name+"」的明文？",
		"明文将写入剪贴板，粘贴到下游工具后建议清空剪贴板。确认周围无人窥屏再继续。",
		"复制明文", func() {
			s.pendingKeyCopyID = id
		})
}

// revealAndCopy decrypts the confirmed key onto the clipboard. It runs on
// the main thread on purpose: the reveal is one indexed read plus a decrypt,
// and the clipboard write needs the render context.
func (s *uiState) revealAndCopy(c *gui.Context, id int64) {
	token, err := s.app.Admin.RevealClientKey(context.Background(), id)
	if err != nil {
		// Keys minted before encrypted storage have no plaintext to reveal;
		// rotation is the way out, so say that instead of showing raw English.
		if errors.Is(err, store.ErrClientKeyNotRecoverable) {
			s.flash("该密钥创建于旧版本，无法取回明文；轮换一次即可获得可复制的新密钥", true)
			return
		}
		s.flash("复制失败: "+err.Error(), true)
		return
	}
	c.WriteClipboard(token)
	s.flash("已复制到剪贴板", false)
}
