export interface PromptField {
  key: string
  label: string
  /** text (padrão), secret (senha, mascarada) ou toggle (sim/não). */
  kind?: 'text' | 'secret' | 'toggle'
}
