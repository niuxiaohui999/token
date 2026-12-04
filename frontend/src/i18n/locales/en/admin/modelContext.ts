export default {
  modelContext: {
    title: 'Model Context',
    description:
      'Register model context windows (tokens). The gateway pre-checks requests for registered models: input alone over the window fails fast; input + max_tokens over the window auto-clamps max_tokens and proceeds. Unregistered models are not checked.',
    add: 'Add Model',
    edit: 'Edit Model Context',
    delete: 'Delete Entry',
    deleteConfirm: 'Delete the context window entry for {model}? The model will no longer be pre-checked.',
    unlimited: 'Unlimited',
    invalidForm: 'Please fill in the model name and a positive integer context window',
    failedToLoad: 'Failed to load model context entries',
    failedToSave: 'Failed to save model context entry',
    failedToDelete: 'Failed to delete model context entry',
    columns: {
      model: 'Model',
      contextWindow: 'Context Window (tokens)',
      maxOutputTokens: 'Max Output (tokens)',
      updatedAt: 'Updated At',
      actions: 'Actions',
    },
    form: {
      model: 'Model Name',
      modelPlaceholder: 'e.g. qwen3.8-27b',
      contextWindow: 'Context Window (tokens)',
      contextWindowHint: 'Total input + output token limit of the model; use the upstream official spec (e.g. 262144)',
      maxOutputTokens: 'Max Output Tokens (optional)',
      maxOutputTokensHint:
        'When set, any request max_tokens is clamped to this value; empty = check against the context window only',
    },
  },
}
