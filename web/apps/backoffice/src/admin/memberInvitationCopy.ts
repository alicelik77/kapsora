/** Copy for the manual member onboarding flow, kept together for both app languages. */
const en = {
  back: 'Invitations',
  title: 'Member invitations',
  intro:
    'Create a reviewed invitation for an identified person. A separate administrator must approve it before any proof can be handed off.',
  newTitle: 'New member invitation',
  verifyNotice:
    "Verify the intended recipient through your institution's established process. A matching name or email is not proof of identity. Manual handoff is not email delivery.",
  disabled: 'Manual invitation handoff is disabled on this installation.',
  findPerson: 'Find person',
  selectPerson: 'Selected person',
  selectPlaceholder: 'Select a person',
  access: 'Account access will be limited to {{name}}.',
  email: 'Recipient email for the reviewed intent',
  method: 'Verification method',
  inPerson: 'Verified in person',
  knownChannel: 'Verified through an established channel',
  institutionProcess: 'Institution verification process',
  reference: 'Institution reference (no identity documents)',
  makerConfirm: 'I verified this recipient and the person target using the stated method.',
  create: 'Create for review',
  retry: 'Retry same request',
  startOver: 'Start over',
  queue: 'Review queue',
  loading: 'Loading invitations…',
  empty: 'No invitations in this state.',
  review: 'Awaiting your review',
  previous: 'Previous',
  next: 'Next',
  detailLoading: 'Loading invitation…',
  detailIntro: 'Reviewed member account invitation',
  person: 'Person',
  recipient: 'Recipient',
  status: 'Status',
  delivery: 'Delivery',
  manual: 'Manual handoff',
  expires: 'Expires',
  accessDetail:
    'The account will show this person’s information. The recipient chooses their own password.',
  approval: 'Independent approval',
  approvalNotice:
    "Verify the exact person and recipient yourself through the institution's process. Approval does not send email.",
  checkerConfirm: 'I independently verified this exact target and recipient.',
  approve: 'Approve invitation',
  handoff: 'Manual proof handoff',
  handoffNotice:
    "Verify the recipient through the institution's established process before handing off. This action replaces the earlier proof. No email is sent.",
  reveal: 'Reveal new proof',
  proofNotice:
    'Copy the proof now and deliver it through your approved secure channel. It disappears when you leave or change context.',
  copy: 'Copy proof',
  copied: 'Copied',
  copyFailed: 'Clipboard unavailable. Select and copy the proof manually.',
  clear: 'Clear proof',
  cancel: 'Cancel invitation',
  state: (value: string) =>
    (
      ({
        AWAITING_APPROVAL: 'Awaiting approval',
        PENDING: 'Ready to accept',
        ACCEPTED: 'Accepted',
        CANCELLED: 'Cancelled',
        EXPIRED: 'Expired',
        READY_FOR_HANDOFF: 'Ready for handoff',
        MANUAL_HANDOFF: 'Handed off manually',
      }) as Record<string, string>
    )[value] ?? value,
};

const tr: typeof en = {
  back: 'Davetler',
  title: 'Üye davetleri',
  intro:
    'Kimliği belirlenmiş bir kişi için davet oluşturun. Davet kodu verilmeden önce başka bir yönetici onaylamalıdır.',
  newTitle: 'Yeni üye daveti',
  verifyNotice:
    'Alıcıyı kurumunuzun yerleşik yöntemiyle doğrulayın. İsim veya e-posta eşleşmesi kimlik kanıtı değildir. Elle teslim, e-posta gönderimi değildir.',
  disabled: 'Bu kurulumda elle davet teslimi kapalı.',
  findPerson: 'Kişi ara',
  selectPerson: 'Seçilen kişi',
  selectPlaceholder: 'Kişi seçin',
  access: 'Hesap erişimi yalnızca {{name}} için açılacak.',
  email: 'Alıcının e-posta adresi',
  method: 'Doğrulama yöntemi',
  inPerson: 'Yüz yüze doğrulandı',
  knownChannel: 'Yerleşik kanaldan doğrulandı',
  institutionProcess: 'Kurum süreciyle doğrulandı',
  reference: 'Kurum referansı (kimlik belgesi değil)',
  makerConfirm: 'Bu alıcıyı ve seçilen kişiyi belirtilen yöntemle doğruladım.',
  create: 'Onaya gönder',
  retry: 'Aynı isteği yeniden dene',
  startOver: 'Yeniden başla',
  queue: 'İnceleme kuyruğu',
  loading: 'Davetler yükleniyor…',
  empty: 'Bu durumda davet yok.',
  review: 'Onayınızı bekliyor',
  previous: 'Önceki',
  next: 'Sonraki',
  detailLoading: 'Davet yükleniyor…',
  detailIntro: 'İncelenmiş üye hesabı daveti',
  person: 'Kişi',
  recipient: 'Alıcı',
  status: 'Durum',
  delivery: 'Teslim',
  manual: 'Elle teslim',
  expires: 'Son geçerlilik',
  accessDetail: 'Hesap bu kişinin bilgilerini gösterecek. Alıcı kendi parolasını belirler.',
  approval: 'Bağımsız onay',
  approvalNotice: 'Kişiyi ve alıcıyı kurum süreciyle kendiniz doğrulayın. Onay e-posta göndermez.',
  checkerConfirm: 'Seçilen kişiyi ve alıcıyı bağımsız doğruladım.',
  approve: 'Daveti onayla',
  handoff: 'Davet kodunu elle teslim',
  handoffNotice:
    'Teslimden önce alıcıyı kurumunuzun yerleşik yöntemiyle doğrulayın. Bu işlem önceki kodu geçersiz kılar. E-posta gönderilmez.',
  reveal: 'Yeni kod göster',
  proofNotice:
    'Kodu şimdi kopyalayıp onaylı güvenli kanalınızdan iletin. Sayfadan çıkınca veya kurum ya da kullanıcı değişince kaybolur.',
  copy: 'Kodu kopyala',
  copied: 'Kopyalandı',
  copyFailed: 'Pano kullanılamıyor. Kodu seçip elle kopyalayın.',
  clear: 'Kodu temizle',
  cancel: 'Daveti iptal et',
  state: (value: string) =>
    (
      ({
        AWAITING_APPROVAL: 'Onay bekliyor',
        PENDING: 'Kabule hazır',
        ACCEPTED: 'Kabul edildi',
        CANCELLED: 'İptal edildi',
        EXPIRED: 'Süresi doldu',
        READY_FOR_HANDOFF: 'Teslime hazır',
        MANUAL_HANDOFF: 'Elle teslim edildi',
      }) as Record<string, string>
    )[value] ?? value,
};

export function memberInvitationCopy(language: string) {
  return language.startsWith('tr') ? tr : en;
}
