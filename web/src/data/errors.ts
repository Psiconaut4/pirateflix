export class HttpError extends Error {
  status: number
  code: string
  retryAfterSec: number | null

  constructor(status: number, code: string, message: string, retryAfterSec: number | null = null) {
    super(message)
    this.name = 'HttpError'
    this.status = status
    this.code = code
    this.retryAfterSec = retryAfterSec
    Object.setPrototypeOf(this, HttpError.prototype)
  }
}

export const GENERIC_ERROR = 'Algo deu errado. Tente de novo.'

/** Mensagem humana para mostrar na tela (nunca detalhes técnicos). */
export function errorMessage(e: unknown, fallback: string = GENERIC_ERROR): string {
  if (e instanceof HttpError && e.message) return e.message
  return fallback
}

export function defaultMessage(status: number): string {
  if (status === 401) return 'Sua sessão terminou. Entre de novo.'
  if (status === 403) return 'Você não tem permissão para isso.'
  if (status === 404) return 'Não encontramos o que você procurava.'
  if (status === 429) return 'Muitas tentativas. Tente de novo em instantes.'
  if (status >= 500) return 'O servidor teve um problema. Tente de novo em instantes.'
  return GENERIC_ERROR
}
