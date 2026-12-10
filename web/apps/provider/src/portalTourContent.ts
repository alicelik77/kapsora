const copy = {
  en: {
    openEligibility: ['Check eligibility', 'Click Eligibility to check a member.'],
    memberSearch: ['Find a member', 'Type the member name here.'],
    memberPick: ['Choose the member', 'Click the matching member in the results.'],
    service: ['Choose a service', 'Select the service you want to check.'],
    date: ['Check the service date', 'Enter or confirm the service date.'],
    quantity: ['Check the quantity', 'Enter or confirm the requested quantity.'],
    result: [
      'Check eligibility',
      'If a plan choice appears, select it. Then check the automatic result and its reasons.',
    ],
    invoiceStatus: ['Filter invoices', 'Select a status to inspect invoices.'],
    invoiceList: ['Open invoices', 'Click Invoices to see the invoice list.'],
    invoiceOpen: ['Open an invoice', 'Click an invoice to inspect its details.'],
    invoiceDetail: ['Review the invoice', 'Check its status, amounts, and allocation totals.'],
    invoiceTotals: [
      'Check the totals',
      'Compare the payable amount, allocated total, and difference.',
    ],
    deskArrivals: ['Review arrivals', 'Check the arrivals listed for the desk.'],
    deskToken: ['Enter the voucher', 'Type the guest voucher token in the matching arrival.'],
    deskCheckIn: ['Check in the guest', 'Click Check in after verifying the voucher.'],
    deskDepartures: ['Review departures', 'Check the departures listed for the desk.'],
    access: ['Review your workspace', 'Open Help for the tasks available to this account.'],
    missing:
      'This control is unavailable here. Check your access or data, then restart the guide from Help.',
  },
  tr: {
    openEligibility: [
      'Uygunluğu kontrol edin',
      'Üyenin uygunluğunu kontrol etmek için Uygunluk bağlantısına tıklayın.',
    ],
    memberSearch: ['Üyeyi bulun', 'Üyenin adını buraya yazın.'],
    memberPick: ['Üyeyi seçin', 'Sonuçlardaki doğru üyeye tıklayın.'],
    service: ['Hizmeti seçin', 'Kontrol edeceğiniz hizmeti seçin.'],
    date: ['Hizmet tarihini kontrol edin', 'Hizmet tarihini girin veya doğrulayın.'],
    quantity: ['Miktarı kontrol edin', 'İstenen miktarı girin veya doğrulayın.'],
    result: [
      'Uygunluğu kontrol edin',
      'Plan seçimi görünürse seçin. Sonra otomatik uygunluk sonucunu ve gerekçelerini inceleyin.',
    ],
    invoiceStatus: ['Faturaları süzün', 'Faturaları incelemek için bir durum seçin.'],
    invoiceList: ['Faturaları açın', 'Fatura listesini görmek için Faturalar’a tıklayın.'],
    invoiceOpen: ['Faturayı açın', 'Ayrıntıları incelemek için bir faturaya tıklayın.'],
    invoiceDetail: [
      'Faturayı inceleyin',
      'Durumunu, tutarlarını ve dağıtım toplamlarını kontrol edin.',
    ],
    invoiceTotals: [
      'Toplamları kontrol edin',
      'Ödenecek tutarı, dağıtılan toplamı ve farkı karşılaştırın.',
    ],
    deskArrivals: ['Girişleri inceleyin', 'Resepsiyondaki girişleri kontrol edin.'],
    deskToken: ['Kuponu girin', 'Misafirin kupon kodunu ilgili girişe yazın.'],
    deskCheckIn: [
      'Misafir girişini yapın',
      'Kuponu doğruladıktan sonra Giriş yap düğmesine tıklayın.',
    ],
    deskDepartures: ['Çıkışları inceleyin', 'Resepsiyondaki çıkışları kontrol edin.'],
    access: [
      'Çalışma alanınızı inceleyin',
      'Bu hesapla kullanılabilen görevler için Yardım’ı açın.',
    ],
    missing:
      'Bu kontrol burada kullanılamıyor. Erişimi veya verileri kontrol edip Yardım’dan rehberi yeniden başlatın.',
  },
} as const;

export type ProviderTourCopyKey = Exclude<keyof typeof copy.en, 'missing'>;

export function providerTourCopy(language: string, key: ProviderTourCopyKey) {
  const selected = language.startsWith('tr') ? copy.tr : copy.en;
  const [title, body] = selected[key];
  return { title, body, missing: selected.missing };
}
