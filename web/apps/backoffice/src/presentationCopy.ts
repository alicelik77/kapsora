/** Short, local presentation copy. Domain labels still come from the shared translations. */
const copy = {
  tr: {
    workspace: 'Çalışma alanı',
    sections: {
      work: 'Günlük işlemler',
      members: 'Üyeler ve haklar',
      finance: 'Finans ve ağ',
      manage: 'Yönetim',
    },
    greeting: 'Bugün nereden başlamak istersiniz?',
    intro: 'Yetkinize uygun bir işlemle başlayın.',
    priority: 'Başlamak için',
    noTasks:
      'Bu çalışma alanında henüz bir işlem görünmüyor. Hesap ve yetkilerinizi inceleyebilirsiniz.',
    directory: 'Tüm alanlar',
    directoryHint: 'Yetkinize açık çalışma alanları',
    profile: 'Hesap ve yetkiler',
    claimsLabel: 'Başvuru kayıtları',
    waitingHint: 'İnceleme ve ödeme bekleyen kayıtlar',
    overviewHint: 'Talep durumu ve bekleme süresi',
    count: 'Adet',
    amount: 'Tutar',
    tasks: {
      reviewInvoices: {
        title: 'İcmalleri incele',
        purpose: 'İcmallerdeki faturalar için karar verin.',
      },
      viewInvoices: {
        title: 'İcmalleri görüntüle',
        purpose: 'İcmal başlıklarını ve tutarları inceleyin.',
      },
      approveSettlements: {
        title: 'Mutabakatları onayla',
        purpose: 'İcmal sonrası ödeme kararlarını inceleyin.',
      },
      recordPayments: {
        title: 'Ödeme kaydı gir',
        purpose: 'Onaylı mutabakatların ödeme bilgisini kaydedin.',
      },
      viewSettlements: {
        title: 'Mutabakatları görüntüle',
        purpose: 'Ödeme durumlarını ve tutarları inceleyin.',
      },
      reviewReimbursements: {
        title: 'Geri ödemeleri incele',
        purpose: 'Geri ödeme taleplerini değerlendirin.',
      },
      reviewMedicalReports: {
        title: 'Tıbbi raporları incele',
        purpose: 'Rapor kararlarını tıbbi kayıtlarla değerlendirin.',
      },
      reviewMedicalClaims: {
        title: 'Başvuruları tıbben incele',
        purpose: 'Başvuruların tıbbi aşamasını değerlendirin.',
      },
      reviewFinancialClaims: {
        title: 'Başvuruları mali yönden incele',
        purpose: 'Başvuruların mali aşamasını değerlendirin.',
      },
      manageMembers: {
        title: 'Üyeleri yönet',
        purpose: 'Üye bilgilerini ve kayıtlarını güncelleyin.',
      },
      viewMembers: { title: 'Üye kaydı bul', purpose: 'Üye kayıtlarında arama yapın.' },
      reviewRequests: {
        title: 'Talepleri incele',
        purpose: 'Hizmet taleplerinin karar aşamasına gidin.',
      },
      createRequests: { title: 'Talep oluştur', purpose: 'Yeni bir hizmet talebi başlatın.' },
      viewRequests: {
        title: 'Talepleri görüntüle',
        purpose: 'Hizmet taleplerinin durumunu inceleyin.',
      },
      viewClaims: {
        title: 'Başvuruları görüntüle',
        purpose: 'Başvuru kayıtlarını ve durumlarını inceleyin.',
      },
      openWorklist: {
        title: 'Bana atanan işleri aç',
        purpose: 'İş listenizdeki kayıtları inceleyin.',
      },
      openArea: { title: 'Alanı aç', purpose: 'Bu çalışma alanındaki işlemlere göz atın.' },
    },
  },
  en: {
    workspace: 'Workspace',
    sections: {
      work: 'Daily work',
      members: 'Members and benefits',
      finance: 'Finance and network',
      manage: 'Management',
    },
    greeting: 'Where would you like to start?',
    intro: 'Start with an action available to your role.',
    priority: 'Start here',
    noTasks: 'No work area is available yet. You can review your account and access.',
    directory: 'All areas',
    directoryHint: 'Workspaces available to your role',
    profile: 'Account and access',
    claimsLabel: 'Claims',
    waitingHint: 'Records awaiting review or payment',
    overviewHint: 'Claim status and time waiting',
    count: 'Count',
    amount: 'Amount',
    tasks: {
      reviewInvoices: {
        title: 'Review billing batches',
        purpose: 'Decide on invoices in each batch.',
      },
      viewInvoices: { title: 'View billing batches', purpose: 'Inspect batch headers and totals.' },
      approveSettlements: {
        title: 'Approve settlements',
        purpose: 'Inspect settlements after batch review.',
      },
      recordPayments: {
        title: 'Record payments',
        purpose: 'Enter payment details for approved settlements.',
      },
      viewSettlements: { title: 'View settlements', purpose: 'Inspect payment status and totals.' },
      reviewReimbursements: {
        title: 'Review reimbursements',
        purpose: 'Assess reimbursement requests.',
      },
      reviewMedicalReports: {
        title: 'Review medical reports',
        purpose: 'Assess reports using medical records.',
      },
      reviewMedicalClaims: {
        title: 'Review claims medically',
        purpose: 'Assess the medical stage of claims.',
      },
      reviewFinancialClaims: {
        title: 'Review claims financially',
        purpose: 'Assess the financial stage of claims.',
      },
      manageMembers: { title: 'Manage members', purpose: 'Update member details and records.' },
      viewMembers: { title: 'Find a member', purpose: 'Search member records.' },
      reviewRequests: {
        title: 'Review requests',
        purpose: 'Go to service requests for decisions.',
      },
      createRequests: { title: 'Create a request', purpose: 'Start a new service request.' },
      viewRequests: { title: 'View requests', purpose: 'Inspect service request status.' },
      viewClaims: { title: 'View claims', purpose: 'Inspect claim records and status.' },
      openWorklist: {
        title: 'Open my assigned work',
        purpose: 'Inspect records on your worklist.',
      },
      openArea: { title: 'Open area', purpose: 'Explore the work available in this area.' },
    },
  },
} as const;

export function presentationCopy(language: string) {
  return language.startsWith('en') ? copy.en : copy.tr;
}
