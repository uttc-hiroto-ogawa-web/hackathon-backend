package test

import (
	"strings"
	"testing"

	"hackathon-backend/util"

	"github.com/stretchr/testify/assert"
)

func TestIsValidUsername(t *testing.T) {
	assert.True(t, util.IsValidUsername("a"))
	assert.True(t, util.IsValidUsername("Abc+-*@123")) // 10文字ちょうど
	assert.False(t, util.IsValidUsername(""))
	assert.False(t, util.IsValidUsername("abcdefghijk")) // 11文字
	assert.False(t, util.IsValidUsername("a b"))
	assert.False(t, util.IsValidUsername("a=b"))
	assert.False(t, util.IsValidUsername("ａｂｃ")) // 全角
	assert.False(t, util.IsValidUsername("a'--"))
}

func TestIsValidEmailByPolicy(t *testing.T) {
	assert.True(t, util.IsValidEmailByPolicy("a@b.co"))
	assert.True(t, util.IsValidEmailByPolicy("user+tag@x.jp"))
	assert.False(t, util.IsValidEmailByPolicy("abc"))
	assert.False(t, util.IsValidEmailByPolicy("a@b@c.jp"))
	assert.False(t, util.IsValidEmailByPolicy("this-is-too-long-address@example.com")) // 20文字超
	assert.False(t, util.IsValidEmailByPolicy("a=b@c.jp"))
}

func TestIsValidPassword(t *testing.T) {
	assert.True(t, util.IsValidPassword("abcdefgh12"))              // 英字+数字
	assert.True(t, util.IsValidPassword("abcdefghi*"))              // 英字+記号
	assert.True(t, util.IsValidPassword("1234567890@"))             // 数字+記号
	assert.False(t, util.IsValidPassword("abcdefghij"))             // 英字のみ
	assert.False(t, util.IsValidPassword("1234567890"))             // 数字のみ
	assert.False(t, util.IsValidPassword("abc123"))                 // 短い
	assert.False(t, util.IsValidPassword(strings.Repeat("a1", 16))) // 32文字
	assert.False(t, util.IsValidPassword("abcdefgh12 "))            // 空白
	assert.False(t, util.IsValidPassword("abcdefgh12="))            // 許可外の記号
}

func TestIsValidAge(t *testing.T) {
	assert.True(t, util.IsValidAge(10))
	assert.True(t, util.IsValidAge(150))
	assert.False(t, util.IsValidAge(9))
	assert.False(t, util.IsValidAge(151))
}

func TestIsValidAddress(t *testing.T) {
	assert.True(t, util.IsValidAddress("Tokyo-1-2-3"))
	assert.False(t, util.IsValidAddress(""))
	assert.False(t, util.IsValidAddress(strings.Repeat("a", 51)))
	assert.False(t, util.IsValidAddress("Tokyo 1"))
	assert.False(t, util.IsValidAddress("a=1"))
}

func TestIsValidFuriganaAndName(t *testing.T) {
	assert.True(t, util.IsValidFurigana("ヤマダタロウ"))
	assert.True(t, util.IsValidFurigana("ヤマダー"))
	assert.False(t, util.IsValidFurigana("やまだ"))
	assert.False(t, util.IsValidFurigana("Yamada"))

	assert.True(t, util.IsValidName("山田 太郎"))
	assert.False(t, util.IsValidName(""))
	assert.False(t, util.IsValidName("<b>山田</b>"))
	assert.False(t, util.IsValidName("O'Brien"))
}
