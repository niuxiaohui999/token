package service

import "errors"

var (
	// ErrUsageAlertRuleNotFound 表示规则不存在。
	ErrUsageAlertRuleNotFound = errors.New("usage alert rule not found")
	// ErrUsageAlertRuleNameExists 表示规则名重复。
	ErrUsageAlertRuleNameExists = errors.New("usage alert rule name already exists")
	// ErrUsageAlertInvalidRule 表示规则参数不合法。
	ErrUsageAlertInvalidRule = errors.New("usage alert rule is invalid")
)
