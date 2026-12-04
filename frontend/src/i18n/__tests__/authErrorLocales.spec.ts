import { describe, expect, it } from 'vitest'

import { extractI18nErrorMessage } from '@/utils/apiError'
import en from '../locales/en'
import zh from '../locales/zh'

/**
 * 后端 auth 相关 ApplicationError 的 reason（键名即 reason 字面量）。
 * 来源：backend/internal/service/{auth_service,turnstile_service,tencent_captcha_service,
 * aliyun_captcha_service,totp_service}.go。
 *
 * auth.errors 命中则显示此处文案，未命中会回落后端 message（英文原文），
 * 所以后端新增认证类错误码时必须同步补这张表——本测试就是拦住这个漏改的。
 */
const REQUIRED_AUTH_ERROR_CODES = [
  // 凭据 / 账号状态
  'INVALID_CREDENTIALS',
  'INVALID_USER',
  'INVALID_EMAIL',
  'USER_NOT_ACTIVE',
  'SERVICE_UNAVAILABLE',
  'BACKEND_MODE_ADMIN_ONLY',
  // 人机验证
  'TURNSTILE_VERIFICATION_FAILED',
  'TURNSTILE_NOT_CONFIGURED',
  'TURNSTILE_INVALID_SECRET_KEY',
  'TENCENT_CAPTCHA_VERIFICATION_FAILED',
  'TENCENT_CAPTCHA_NOT_CONFIGURED',
  'ALIYUN_CAPTCHA_VERIFICATION_FAILED',
  'ALIYUN_CAPTCHA_NOT_CONFIGURED',
  'CAPTCHA_INVALID_CREDENTIALS',
  'CAPTCHA_PROVIDER_CONFLICT',
  // 两步验证
  'TOTP_INVALID_CODE',
  // 注册
  'EMAIL_EXISTS',
  'REGISTRATION_DISABLED',
  'EMAIL_VERIFY_REQUIRED',
  'INVITATION_CODE_REQUIRED',
  'INVITATION_CODE_INVALID',
  'OAUTH_INVITATION_REQUIRED',
] as const

type ErrorTable = Record<string, string>

function authErrors(messages: unknown): ErrorTable {
  const auth = (messages as { auth?: { errors?: ErrorTable } }).auth
  return auth?.errors ?? {}
}

/** 复刻 vue-i18n 的缺失键行为：查不到就原样返回 key。 */
function fakeTranslate(messages: unknown) {
  return (key: string): string => {
    const value = key
      .split('.')
      .reduce<unknown>(
        (acc, segment) => (acc as Record<string, unknown> | undefined)?.[segment],
        messages,
      )
    return typeof value === 'string' ? value : key
  }
}

describe('auth error locale coverage', () => {
  const zhErrors = authErrors(zh)
  const enErrors = authErrors(en)

  it('translates every code the login/registration flow can surface', () => {
    for (const code of REQUIRED_AUTH_ERROR_CODES) {
      expect(zhErrors[code], `zh auth.errors.${code} is missing`).toBeTruthy()
      expect(enErrors[code], `en auth.errors.${code} is missing`).toBeTruthy()
    }
  })

  it('keeps Chinese and English tables on the same key set', () => {
    expect(Object.keys(zhErrors).sort()).toEqual(Object.keys(enErrors).sort())
  })

  it('never leaks whether an account exists (INVALID_USER mirrors INVALID_CREDENTIALS)', () => {
    expect(zhErrors.INVALID_USER).toBe(zhErrors.INVALID_CREDENTIALS)
    expect(enErrors.INVALID_USER).toBe(enErrors.INVALID_CREDENTIALS)
  })

  it('has no empty messages', () => {
    for (const [code, message] of Object.entries(zhErrors)) {
      expect(message.trim(), `zh auth.errors.${code} is empty`).not.toBe('')
    }
    for (const [code, message] of Object.entries(enErrors)) {
      expect(message.trim(), `en auth.errors.${code} is empty`).not.toBe('')
    }
  })

  it('resolves a raw backend error to the localized string instead of the English message', () => {
    const t = fakeTranslate(zh)
    // 后端登录失败时的真实信封形状（api client 拦截器归一化后）
    const backendError = {
      status: 401,
      code: 401,
      reason: 'INVALID_CREDENTIALS',
      message: 'invalid email or password',
    }

    const resolved = extractI18nErrorMessage(backendError, t, 'auth.errors', '登录失败')

    expect(resolved).toBe(zhErrors.INVALID_CREDENTIALS)
    expect(resolved).not.toBe('invalid email or password')
  })
})
