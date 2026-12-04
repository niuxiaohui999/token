export default {
  modelContext: {
    title: '模型上下文',
    description:
      '登记模型的上下文窗口（token）。网关会对已登记模型做请求预检：输入单独超窗立即报错；输入 + max_tokens 超窗时自动调低 max_tokens 放行。未登记的模型不做预检。',
    add: '登记模型',
    edit: '编辑模型上下文',
    delete: '删除登记',
    deleteConfirm: '删除 {model} 的上下文窗口登记？删除后该模型不再做预检。',
    unlimited: '不限制',
    invalidForm: '请填写模型名与正整数上下文窗口',
    failedToLoad: '加载模型上下文登记失败',
    failedToSave: '保存模型上下文登记失败',
    failedToDelete: '删除模型上下文登记失败',
    columns: {
      model: '模型',
      contextWindow: '上下文窗口（token）',
      maxOutputTokens: '输出上限（token）',
      updatedAt: '更新时间',
      actions: '操作',
    },
    form: {
      model: '模型名',
      modelPlaceholder: '如 qwen3.8-27b',
      contextWindow: '上下文窗口（token）',
      contextWindowHint: '模型输入 + 输出的总 token 上限，填上游官方规格值（如 262144）',
      maxOutputTokens: '输出 token 硬上限（可选）',
      maxOutputTokensHint: '填写后，任何请求的 max_tokens 都会被钳到该值以内；留空 = 只按上下文窗口预检',
    },
  },
}
