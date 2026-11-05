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

func TestIsValidUsername_Japanese(t *testing.T) {
	assert.True(t, util.IsValidUsername("やまだ"))
	assert.True(t, util.IsValidUsername("山田太郎"))
	assert.True(t, util.IsValidUsername("山田たろう1"))
	assert.True(t, util.IsValidUsername("ヤマダタロウ"))       // カタカナ
	assert.True(t, util.IsValidUsername("ヴィクター"))        // カタカナ(ヴ・長音符)
	assert.True(t, util.IsValidUsername("らーめん"))         // 長音符
	assert.True(t, util.IsValidUsername("佐々木"))          // 踊り字
	assert.True(t, util.IsValidUsername("山田太郎花子一二三四"))   // 10文字ちょうど(全部漢字)
	assert.False(t, util.IsValidUsername("山田太郎花子一二三四五")) // 11文字
	// 許可していない文字
	assert.False(t, util.IsValidUsername("ﾔﾏﾀﾞ"))         // 半角カナは不可
	assert.False(t, util.IsValidUsername("山田　太郎"))        // 全角スペース
	assert.False(t, util.IsValidUsername("山田 太郎"))        // 半角スペース
	assert.False(t, util.IsValidUsername("山田！"))          // 全角記号
	assert.False(t, util.IsValidUsername("山田😀"))          // 絵文字
	assert.False(t, util.IsValidUsername("山田\u200b"))     // ゼロ幅スペース(見えない文字)
	assert.False(t, util.IsValidUsername("か\u3099"))      // 結合文字(濁点)
	assert.False(t, util.IsValidUsername("\U00020BB7野家")) // BMP外の漢字(𠮷)
	// HTML / SQL 用の記号は日本語と組み合わせても通らない
	assert.False(t, util.IsValidUsername("山田<b>"))
	assert.False(t, util.IsValidUsername("山田'or'1"))
	assert.False(t, util.IsValidUsername("山田\"x"))
	assert.False(t, util.IsValidUsername("山田;--"))
	assert.False(t, util.IsValidUsername("山田\n"))
	assert.False(t, util.IsValidUsername("山田\xff")) // 不正なUTF-8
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

func TestIsValidAddress_Japanese(t *testing.T) {
	assert.True(t, util.IsValidAddress("東京都渋谷区道玄坂1-2-3"))
	assert.True(t, util.IsValidAddress("おおさかしきたく"))
	assert.True(t, util.IsValidAddress("東京都渋谷区ヒカリエビル3F")) // カタカナ
	assert.True(t, util.IsValidAddress(strings.Repeat("東", 50)))
	assert.False(t, util.IsValidAddress(strings.Repeat("東", 51)))
	assert.False(t, util.IsValidAddress("東京都 渋谷区"))        // 空白
	assert.False(t, util.IsValidAddress("東京都渋谷区<script>")) // HTML
	assert.False(t, util.IsValidAddress("東京都渋谷区';DROP"))   // SQL
	assert.False(t, util.IsValidAddress("ﾋﾞﾙ"))            // 半角カナは不可
	assert.False(t, util.IsValidAddress("東京都渋谷区\u200b1"))  // ゼロ幅スペース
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
