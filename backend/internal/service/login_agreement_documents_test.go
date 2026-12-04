//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// legacyLoginAgreementDocumentsJSON 是历史上被持久化进 settings 的旧默认文档集
// （四份，内容全空）。生产库在首次启动时就已经写入了这份值，
// 因此仅修改 defaultLoginAgreementDocuments() 无法触达存量库。
const legacyLoginAgreementDocumentsJSON = `[{"id":"terms","title":"服务条款","content_md":""},{"id":"usage-policy","title":"使用政策","content_md":""},{"id":"supported-regions","title":"支持的国家和地区","content_md":""},{"id":"service-specific-terms","title":"服务特定条款","content_md":""}]`

func TestDefaultLoginAgreementDocumentsShape(t *testing.T) {
	docs := defaultLoginAgreementDocuments()

	require.Len(t, docs, 2, "内置协议文档应为两份：用户协议与服务条款 / 隐私政策")
	require.Equal(t, []string{"terms", "privacy-policy"}, []string{
		docs[0].ID, docs[1].ID,
	})
	require.Equal(t, "用户协议与服务条款", docs[0].Title)
	require.Equal(t, "隐私政策", docs[1].Title)

	for i, doc := range docs {
		require.NotEmpty(t, doc.Title, "第 %d 份文档标题不应为空", i)
		require.NotEmpty(t, doc.ContentMD, "第 %d 份文档应有占位正文，否则前端只能显示空状态", i)
	}

	// 占位文本必须自证「未定稿」，避免被误当成正式法务文本发布。
	for _, doc := range docs {
		require.Contains(t, doc.ContentMD, "占位文本", "占位正文需明确标注未定稿")
		require.Contains(t, doc.ContentMD, "待填写", "占位正文需保留待填写章节")
	}
}

func TestParseLoginAgreementDocumentsFallsBackToDefaults(t *testing.T) {
	for name, raw := range map[string]string{
		"空字符串":    "",
		"仅空白":     "   ",
		"非法 JSON": "not-json",
		"空数组":     "[]",
	} {
		t.Run(name, func(t *testing.T) {
			docs := parseLoginAgreementDocuments(raw)
			require.Len(t, docs, 2)
			require.Equal(t, "terms", docs[0].ID)
		})
	}
}

func TestParseLoginAgreementDocumentsUpgradesLegacyUntouchedDefaults(t *testing.T) {
	docs := parseLoginAgreementDocuments(legacyLoginAgreementDocumentsJSON)

	require.Len(t, docs, 2, "未被自定义过的旧默认集应被升级为新的两份文档")
	require.Equal(t, []string{"terms", "privacy-policy"}, []string{
		docs[0].ID, docs[1].ID,
	})
	require.NotEmpty(t, docs[1].ContentMD)
}

// 存量库在 2026-09-21 之前会把「未成年人保护」作为第三份持久化进 settings，
// 仅改默认集触碰不到它，读路径必须自行剔除，否则登录页同意文案会继续显示它。
func TestParseLoginAgreementDocumentsDropsRetiredMinorProtection(t *testing.T) {
	stored := `[{"id":"terms","title":"用户协议与服务条款","content_md":"已上传的用户协议正文"},{"id":"privacy-policy","title":"隐私政策","content_md":"已上传的隐私政策正文"},{"id":"minor-protection","title":"未成年人保护","content_md":"管理员曾上传的未成年人保护正文"}]`

	docs := parseLoginAgreementDocuments(stored)

	require.Len(t, docs, 2, "已撤下的条目必须被剔除")
	require.Equal(t, []string{"terms", "privacy-policy"}, []string{docs[0].ID, docs[1].ID})
	for _, doc := range docs {
		require.NotEqual(t, "minor-protection", doc.ID)
		require.NotContains(t, doc.Title, "未成年人保护")
	}
	// 未撤下的两份正文必须原样保留（撤下动作不得误伤其它文档）。
	require.Equal(t, "已上传的用户协议正文", docs[0].ContentMD)
	require.Equal(t, "已上传的隐私政策正文", docs[1].ContentMD)

	// 写路径同样剔除：保存回库时不应把已撤下条目写回去。
	raw, err := marshalLoginAgreementDocuments(docs)
	require.NoError(t, err)
	require.NotContains(t, raw, "minor-protection")
}

// 只存了已撤下条目（其余为空）时不得产生空文档集，须回落到内置默认集。
func TestParseLoginAgreementDocumentsFallsBackWhenAllRetired(t *testing.T) {
	stored := `[{"id":"minor-protection","title":"未成年人保护","content_md":"x"}]`

	docs := parseLoginAgreementDocuments(stored)

	require.Len(t, docs, 2)
	require.Equal(t, "terms", docs[0].ID)
}

func TestParseLoginAgreementDocumentsPreservesAdminCustomization(t *testing.T) {
	custom := `[{"id":"terms","title":"自定义协议","content_md":"管理员写的内容"}]`

	docs := parseLoginAgreementDocuments(custom)

	require.Len(t, docs, 1, "管理员自定义的文档集不得被默认值覆盖")
	require.Equal(t, "自定义协议", docs[0].Title)
	require.Equal(t, "管理员写的内容", docs[0].ContentMD)
}

func TestParseLoginAgreementDocumentsKeepsLegacyIDsWhenContentPresent(t *testing.T) {
	// 旧 ID 但已有内容 ⇒ 说明管理员编辑过，不应升级。
	edited := `[{"id":"terms","title":"服务条款","content_md":"已填写"},{"id":"usage-policy","title":"使用政策","content_md":""},{"id":"supported-regions","title":"支持的国家和地区","content_md":""},{"id":"service-specific-terms","title":"服务特定条款","content_md":""}]`

	docs := parseLoginAgreementDocuments(edited)

	require.Len(t, docs, 4)
	require.Equal(t, "已填写", docs[0].ContentMD)
}

func TestLoginAgreementRevisionChangesWithContent(t *testing.T) {
	base := defaultLoginAgreementDocuments()
	baseRevision := buildLoginAgreementRevision("2026-03-31", base)

	require.Equal(t, baseRevision, buildLoginAgreementRevision("2026-03-31", base),
		"同一份文档集应产生稳定 revision，否则用户每次登录都会被要求重新同意")

	updated := []LoginAgreementDocument{
		{ID: base[0].ID, Title: base[0].Title, ContentMD: base[0].ContentMD + "\n补充说明"},
		base[1],
	}
	require.NotEqual(t, baseRevision, buildLoginAgreementRevision("2026-03-31", updated),
		"文档内容变化后 revision 必须变化，以触发重新同意")
}

func TestBuildLoginAgreementRevisionIsStableAcrossLegacyUpgrade(t *testing.T) {
	// 升级后的新默认集与直接取默认值应产生同一 revision，
	// 避免存量库因升级动作本身而凭空要求全员重新同意。
	upgraded := parseLoginAgreementDocuments(legacyLoginAgreementDocumentsJSON)
	direct := defaultLoginAgreementDocuments()

	require.Equal(t,
		buildLoginAgreementRevision(defaultLoginAgreementDate, direct),
		buildLoginAgreementRevision(defaultLoginAgreementDate, upgraded),
	)
}
