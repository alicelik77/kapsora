const copy = {
  en: {
    reimbursements: ['Open reimbursements', 'Click Reimbursements.'],
    new: ['Start a reimbursement', 'Click New reimbursement.'],
    service: ['Choose a service', 'Select the service shown on your receipt.'],
    date: ['Enter the service date', 'Enter the date of the service.'],
    provider: ['Choose the provider', 'Select the provider shown on your receipt.'],
    amount: ['Enter the amount', 'Type the amount shown on your receipt.'],
    createRequest: ['Continue to receipt', 'Click Continue to create the service request.'],
    upload: ['Upload the receipt', 'Click here and choose a receipt image or PDF.'],
    scan: ['Wait for the scan', 'The receipt status is here. Continue when the scan says clean.'],
    submitRequest: ['Submit the request', 'Click Check to submit the request for review.'],
    gate: [
      'Check the decision',
      'Read the request status. If it is stopped, end this guide; the bank account step will not appear.',
    ],
    account: ['Enter your account', 'Type your bank account number.'],
    create: ['Create reimbursement', 'Click Create to save the reimbursement draft.'],
    result: ['Review reimbursement', 'Check the saved draft and its submit action.'],
    missing:
      'This step is unavailable. Check the form or status, then restart the guide from Help.',
  },
  tr: {
    reimbursements: ['Geri ödemeleri açın', 'Geri Ödemeler’e tıklayın.'],
    new: ['Geri ödeme başlatın', 'Yeni geri ödeme düğmesine tıklayın.'],
    service: ['Hizmeti seçin', 'Makbuzunuzdaki hizmeti seçin.'],
    date: ['Hizmet tarihini girin', 'Hizmet tarihini girin.'],
    provider: ['Sağlayıcıyı seçin', 'Makbuzunuzdaki sağlayıcıyı seçin.'],
    amount: ['Tutarı girin', 'Makbuzunuzdaki tutarı yazın.'],
    createRequest: ['Makbuza geçin', 'Hizmet talebini oluşturmak için Devam’a tıklayın.'],
    upload: ['Makbuzu yükleyin', 'Buraya tıklayıp makbuz görselini veya PDF’ini seçin.'],
    scan: ['Taramayı bekleyin', 'Makbuzun durumu burada görünür. Tarama temiz çıkınca devam edin.'],
    submitRequest: ['Talebi gönderin', 'Talebi incelemeye göndermek için Kontrol et’e tıklayın.'],
    gate: [
      'Kararı kontrol edin',
      'Talep durumunu okuyun. Talep durdurulduysa rehberi bitirin; banka hesabı adımı görünmez.',
    ],
    account: ['Hesabınızı girin', 'Banka hesap numaranızı yazın.'],
    create: ['Geri ödemeyi oluşturun', 'Geri ödeme taslağını kaydetmek için Oluştur’a tıklayın.'],
    result: ['Geri ödemeyi inceleyin', 'Kaydedilen taslağı ve gönderme düğmesini kontrol edin.'],
    missing:
      'Bu adım kullanılamıyor. Formu veya durumu kontrol edip Yardım’dan rehberi yeniden başlatın.',
  },
} as const;

export type MemberTourCopyKey = Exclude<keyof typeof copy.en, 'missing'>;

export function memberTourCopy(language: string, key: MemberTourCopyKey) {
  const selected = language.startsWith('tr') ? copy.tr : copy.en;
  const [title, body] = selected[key];
  return { title, body, missing: selected.missing };
}
