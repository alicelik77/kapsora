/** Short review guidance kept local to the billing screens. */
export function billingWorkflowCopy(language: string | undefined) {
  const en = language?.startsWith('en');
  return en
    ? {
        listGuidance: 'Choose a submitted or under-review batch to make invoice decisions.',
        listReadOnly: 'Open a batch to view its invoices and decisions.',
        nextStep: 'Next step',
        statusShortcuts: 'Quick status filters',
        submitted: 'Submitted',
        underReview: 'Under review',
        all: 'All',
        review: 'Review',
        view: 'View',
        nextInvoice: 'Open next undecided invoice',
        invoiceSearch: 'Find an invoice in this batch',
        invoiceSearchPlaceholder: 'Invoice number',
        pendingOnly: 'Undecided only',
        shown: (shown: number, total: number) => `${shown} of ${total} invoices shown`,
        noMatches: 'No invoices match these filters.',
        clearFilters: 'Clear invoice filters',
        pending: (count: number, total: number) =>
          `${count} of ${total} invoices still need a decision. Open an invoice to review it.`,
        ready:
          'All invoices have decisions. Review the totals, then use the separate batch decision below if eligible.',
        readOnlyPending: (count: number, total: number) =>
          `${count} of ${total} invoices await a decision. You can view this batch but cannot review it.`,
        readOnlyComplete:
          'All invoices have decisions. You can view this batch but cannot decide it.',
        complete: 'This batch is no longer open for invoice decisions.',
        formOpen: 'Finish or cancel the open invoice decision before switching invoices.',
        optionalNote: 'Add an optional note',
        hideNote: 'Hide optional note',
      }
    : {
        listGuidance: 'Fatura kararı için Gönderilen veya İncelemede durumundaki bir icmali seçin.',
        listReadOnly: 'Faturalarını ve kararlarını görmek için bir icmal açın.',
        nextStep: 'Sıradaki adım',
        statusShortcuts: 'Hızlı durum filtreleri',
        submitted: 'Gönderilen',
        underReview: 'İncelemede',
        all: 'Tümü',
        review: 'İncele',
        view: 'Görüntüle',
        nextInvoice: 'Karar bekleyen faturayı aç',
        invoiceSearch: 'Bu icmalde fatura bul',
        invoiceSearchPlaceholder: 'Fatura numarası',
        pendingOnly: 'Yalnızca karar bekleyenler',
        shown: (shown: number, total: number) => `${total} faturadan ${shown} tanesi gösteriliyor`,
        noMatches: 'Bu filtrelere uyan fatura yok.',
        clearFilters: 'Fatura filtrelerini temizle',
        pending: (count: number, total: number) =>
          `${total} faturanın ${count} tanesi karar bekliyor. İncelemek için bir fatura açın.`,
        ready:
          'Fatura kararları tamamlandı. Toplamları kontrol edip aşağıdaki icmal kararı adımına geçin.',
        readOnlyPending: (count: number, total: number) =>
          `${total} faturanın ${count} tanesi karar bekliyor. Bu icmali görebilirsiniz ancak karar veremezsiniz.`,
        readOnlyComplete:
          'Tüm faturalarda karar var. Bu icmali görebilirsiniz ancak karar veremezsiniz.',
        complete: 'Bu icmal artık fatura kararına açık değil.',
        formOpen: 'Başka faturaya geçmeden açık kararı tamamlayın veya iptal edin.',
        optionalNote: 'İsteğe bağlı açıklama ekle',
        hideNote: 'İsteğe bağlı açıklamayı gizle',
      };
}
