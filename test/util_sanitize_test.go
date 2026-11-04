package test

import (
	"testing"

	"hackathon-backend/util"

	"github.com/stretchr/testify/assert"
)

func TestSanitizeText_EscapesScriptTags(t *testing.T) {
	input := `<script>alert('xss')</script>`
	got := util.SanitizeText(input)

	assert.NotContains(t, got, "<script>")
	assert.Contains(t, got, "&lt;script&gt;")
}

func TestSanitizeText_PlainTextUnchangedContentWise(t *testing.T) {
	input := "これは普通の商品説明文です。"
	got := util.SanitizeText(input)
	assert.Equal(t, input, got)
}

func TestEscapeLike(t *testing.T) {
	assert.Equal(t, `50\%\_off\\`, util.EscapeLike(`50%_off\`))
	assert.Equal(t, "abc", util.EscapeLike("abc"))
}
