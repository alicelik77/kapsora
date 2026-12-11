/** A single-use, memory-only bridge between an eligibility answer and the case form. */
export interface EligibilityCaseDraft {
  personId: string;
  displayName: string;
  serviceDefinitionId: string;
  serviceDate: string;
  quantity: string;
  enrollmentId: string;
}

export class EligibilityDraftStore {
  private context = '';
  private current: { token: string; draft: EligibilityCaseDraft } | null = null;

  setContext(fingerprint: string) {
    if (this.context !== fingerprint) {
      this.context = fingerprint;
      this.current = null;
    }
  }

  issue(draft: EligibilityCaseDraft, expectedContext: string): string | null {
    if (this.context !== expectedContext) return null;
    const token = crypto.randomUUID();
    this.current = { token, draft: { ...draft } };
    return token;
  }

  read(token: string): EligibilityCaseDraft | null {
    return this.current?.token === token ? { ...this.current.draft } : null;
  }

  revoke(token: string) {
    if (this.current?.token === token) this.current = null;
  }
}
