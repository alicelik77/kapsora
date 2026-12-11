import { i18next } from '@kapsora/i18n';
import type { HelpTask, TourStep } from '@kapsora/ui';

type TaskKey =
  | 'member-invitation-create'
  | 'member-invitation-review'
  | 'contract-publication'
  | 'reimbursement-review'
  | 'reimbursement-payment'
  | 'inpatient-medical-review'
  | 'claim-inspect';

type TaskCopy = {
  title: string;
  description: string;
  steps: Record<string, { title: string; body: string; missing?: string }>;
};

const en: Record<TaskKey, TaskCopy> = {
  'claim-inspect': {
    title: 'Inspect a claim',
    description: 'Filter the claims list, open a reference, and check the claim’s current status.',
    steps: {
      filter: {
        title: 'Use the status filter',
        body: 'Choose a status. Select All to see the full list again.',
      },
      row: {
        title: 'Open a claim reference',
        body: 'Select the reference of any claim you want to inspect from the results.',
        missing: 'No claim is visible for this filter. Choose another status or clear the filter.',
      },
      status: {
        title: 'Check the current status',
        body: 'Read the status badge next to the claim reference to see its current stage.',
      },
    },
  },
  'member-invitation-create': {
    title: 'Create a member invitation for independent review',
    description:
      'Verify the person and recipient, then create an invitation that another administrator must approve.',
    steps: {
      search: {
        title: 'Find the person',
        body: 'Search for the exact person whose account access is requested. Use at least two characters.',
      },
      person: {
        title: 'Select the person',
        body: 'Choose the verified person from your scoped results. The eventual account will show this person’s information.',
      },
      email: {
        title: 'Enter the recipient',
        body: 'Enter the email for the recipient you verified through your institution’s process.',
      },
      method: {
        title: 'Record the verification method',
        body: 'Choose the method actually used to verify both the recipient and the person target.',
      },
      reference: {
        title: 'Add the institution reference',
        body: 'Enter an audit reference of at least three characters. Do not enter identity documents.',
      },
      confirm: {
        title: 'Confirm your verification',
        body: 'Check this only after verifying the exact recipient and person target.',
      },
      create: {
        title: 'Send for independent approval',
        body: 'Create the reviewed intent. A separate administrator must approve it before handoff; no email is sent.',
        missing:
          'Creation is unavailable until all fields are complete. If the page says manual handoff is disabled, this installation cannot create this type of invitation.',
      },
      result: {
        title: 'Check the invitation',
        body: 'Read the person, masked recipient, status, and expiry. An awaiting approval status means the maker step is complete.',
      },
    },
  },
  'member-invitation-review': {
    title: 'Independently review a member invitation',
    description:
      'Open an invitation awaiting approval, independently verify its target and recipient, then approve it.',
    steps: {
      queue: {
        title: 'Use the review queue',
        body: 'The queue starts at Awaiting approval. Change it back to that state if another filter is selected.',
      },
      row: {
        title: 'Open an invitation you may review',
        body: 'Choose a row marked for your review. If none appears, there is no eligible invitation in this queue.',
        missing:
          'No invitation awaiting your independent approval is visible. Check the queue and its next page.',
      },
      facts: {
        title: 'Check the exact target',
        body: 'Compare the person and recipient with your independent verification. The maker’s confirmation alone is insufficient.',
      },
      method: {
        title: 'Record your verification',
        body: 'Choose the method you personally used to check this recipient and person.',
        missing:
          'Independent approval is unavailable on this record. It may already be approved, cancelled, expired, or created by you; return to the Awaiting approval queue.',
      },
      reference: {
        title: 'Add your reference',
        body: 'Enter the institution reference for your independent check; use no identity documents.',
      },
      confirm: {
        title: 'Confirm the independent check',
        body: 'Check this only after the exact person and recipient have been verified.',
      },
      approve: {
        title: 'Approve the invitation',
        body: 'Approve only when the details match. This changes the status; it does not deliver a proof or send email.',
      },
      result: {
        title: 'Check the approved status',
        body: 'Confirm the invitation is now ready for handoff. A separate verification is needed when the proof is revealed.',
      },
    },
  },
  'contract-publication': {
    title: 'Review and publish a contract version',
    description:
      'Inspect a submitted version and publish it only if you are an authorized, different reviewer.',
    steps: {
      contract: {
        title: 'Open the relevant contract',
        body: 'Choose the provider and payer contract you intend to review.',
        missing:
          'No contract is visible. Search for the relevant provider or payer contract, or check your contract read access.',
      },
      version: {
        title: 'Open a submitted version',
        body: 'Choose a version marked Under review. Drafts require submission by a manager before publication.',
        missing:
          'This contract has no version under review. Choose another contract or wait for a manager to submit one.',
      },
      status: {
        title: 'Review the frozen version',
        body: 'Check the version status, effective dates, currency, price lists and prices before publication.',
      },
      publish: {
        title: 'Open publication confirmation',
        body: 'This button appears only for a publisher who did not submit this version.',
        missing:
          'Publication is unavailable for this version. It may be outside review, or you may be its submitter.',
      },
      confirm: {
        title: 'Confirm the publication',
        body: 'Read the confirmation and add a review comment if needed. Publishing makes the version effective; verify all prices first.',
      },
      result: {
        title: 'Check the published status',
        body: 'Verify that the version status changed to Published after the command completes.',
      },
    },
  },
  'reimbursement-review': {
    title: 'Review a member reimbursement',
    description:
      'Check the receipt, requested amount, duplicate warning, and masked account before recording a financial decision.',
    steps: {
      filter: {
        title: 'Find submitted reimbursements',
        body: 'Choose Submitted or Under review in the status filter to see cases awaiting a decision.',
      },
      row: {
        title: 'Open a case awaiting review',
        body: 'Open a submitted case. If no row appears, try the other review status or next page.',
        missing: 'No submitted or under review reimbursement is visible for this filter.',
      },
      facts: {
        title: 'Verify the case facts',
        body: 'Check the person, service, date, requested amount, masked account, receipt, and any duplicate warning.',
      },
      choice: {
        title: 'Choose the decision',
        body: 'Select full approval, partial approval, or rejection. Partial and rejection decisions need a reason; partial approval also needs an amount.',
        missing:
          'The decision form is absent. This case may already have a decision or be your own file; choose a Submitted or Under review case.',
      },
      decide: {
        title: 'Record the decision',
        body: 'Submit the completed decision only after checking the evidence. You cannot decide your own reimbursement.',
        missing:
          'The decision form is unavailable. This case may have moved to another status or may be your own file.',
      },
      result: {
        title: 'Check the new status',
        body: 'Confirm the resulting status and approved amount on the case before leaving it.',
      },
    },
  },
  'reimbursement-payment': {
    title: 'Record a reimbursement payment',
    description:
      'Find an approved case and record the payment reference after the transfer has been arranged.',
    steps: {
      filter: {
        title: 'Find approved reimbursements',
        body: 'Choose Approved, Partially approved, or Payment ordered in the status filter.',
      },
      row: {
        title: 'Open an approved case',
        body: 'Open the case whose transfer you are recording.',
        missing: 'No approved or payment ordered reimbursement is visible for this filter.',
      },
      facts: {
        title: 'Check the approved amount and account',
        body: 'Confirm the approved amount and masked account against the actual payment instruction.',
      },
      reference: {
        title: 'Enter the payment reference',
        body: 'Enter the real transfer reference from the payment system.',
        missing:
          'Payment recording is unavailable on this record. It may already be paid or no longer have an approved status; choose an approved case.',
      },
      pay: {
        title: 'Record payment',
        body: 'Record the payment only after the transfer exists. This action marks the case paid; it does not initiate the transfer.',
      },
      result: {
        title: 'Check the payment status',
        body: 'Confirm the status and payment reference in the case sequence.',
      },
    },
  },
  'inpatient-medical-review': {
    title: 'Review a health service claim clinically',
    description:
      'Open a claim in the medical queue, including a known inpatient case when relevant, and decide each clinical line.',
    steps: {
      filter: {
        title: 'Find medical stage claims',
        body: 'Choose Pending medical. The list includes several claim sources; select the case you are reviewing.',
      },
      row: {
        title: 'Open the claim for review',
        body: 'Choose the pending medical claim for the case you are reviewing. The list does not label inpatient source; confirm service type and clinical context on the detail page.',
        missing:
          'No pending medical claim is visible. Check another page or wait for a provider submission.',
      },
      status: {
        title: 'Check the stage and context',
        body: 'Confirm Pending medical, then review diagnoses, descriptions, service dates, exceptions, and any prior return. Protected clinical access may require a purpose confirmation.',
      },
      decision: {
        title: 'Decide each clinical line',
        body: 'Choose approve or reject for each line on clinical grounds. A rejected line requires a reason code.',
        missing:
          'Medical line decisions are unavailable on this record. It may have changed stage, be complete, or be your own file; return to Pending medical claims.',
      },
      save: {
        title: 'Save the line decisions',
        body: 'Complete every line, then save. This records line decisions before any final claim command.',
      },
      approve: {
        title: 'Open the final decision',
        body: 'When every line is decided, check the claim again and open the final approval confirmation. Return or rejection are separate choices when the evidence calls for them.',
        missing:
          'Final approval is unavailable. Complete all line decisions, or check whether the claim changed stage.',
      },
      reason: {
        title: 'Enter the decision reason',
        body: 'Enter the required reason code for this final decision after reviewing the saved line decisions.',
      },
      confirm: {
        title: 'Confirm the final decision',
        body: 'Submit the confirmed decision and wait for the status to change.',
      },
      result: {
        title: 'Check the claim status',
        body: 'Verify the resulting status and the decisions recorded for each line.',
      },
    },
  },
};

const tr: Record<TaskKey, TaskCopy> = {
  'claim-inspect': {
    title: 'Bir hasar dosyasını incele',
    description:
      'Hasarları duruma göre filtreleyin, bir referansı açın ve güncel durumu kontrol edin.',
    steps: {
      filter: {
        title: 'Durum filtresini kullanın',
        body: 'İncelemek istediğiniz durumu seçin. Listeyi sıfırlamak için Tümü seçeneğini kullanın.',
      },
      row: {
        title: 'Hasar referansını açın',
        body: 'Sonuçlardan incelemek istediğiniz hasar dosyasının referansını seçin.',
        missing:
          'Bu filtrede hasar dosyası görünmüyor. Başka bir durum seçin veya filtreyi temizleyin.',
      },
      status: {
        title: 'Güncel durumu kontrol edin',
        body: 'Hasar dosyasının hangi aşamada olduğunu görmek için ayrıntı ekranındaki durum etiketini okuyun.',
      },
    },
  },
  'member-invitation-create': {
    title: 'Bağımsız inceleme için üye daveti oluştur',
    description:
      'Kişiyi ve alıcıyı doğrulayın; başka bir yöneticinin onaylayacağı daveti oluşturun.',
    steps: {
      search: {
        title: 'Kişiyi bulun',
        body: 'Hesap erişimi istenen doğru kişiyi en az iki karakterle arayın.',
      },
      person: {
        title: 'Kişiyi seçin',
        body: 'Kapsamınızda görünen doğrulanmış kişiyi seçin. Hesap bu kişinin bilgilerini gösterecek.',
      },
      email: {
        title: 'Alıcıyı girin',
        body: 'Kurum süreciyle doğruladığınız alıcının e-posta adresini girin.',
      },
      method: {
        title: 'Doğrulama yöntemini kaydedin',
        body: 'Alıcıyı ve kişi hedefini doğrulamak için gerçekten kullandığınız yöntemi seçin.',
      },
      reference: {
        title: 'Kurum referansı ekleyin',
        body: 'En az üç karakterlik denetim referansı girin. Kimlik belgesi eklemeyin.',
      },
      confirm: {
        title: 'Doğrulamayı onaylayın',
        body: 'Tam alıcıyı ve kişi hedefini doğruladıktan sonra işaretleyin.',
      },
      create: {
        title: 'Bağımsız onaya gönderin',
        body: 'İncelenecek daveti oluşturun. Teslimden önce başka bir yönetici onaylamalıdır; e-posta gönderilmez.',
        missing:
          'Tüm alanlar tamamlanmadan oluşturma kullanılamaz. Sayfa elle teslimin kapalı olduğunu söylüyorsa bu kurulumda bu davet oluşturulamaz.',
      },
      result: {
        title: 'Daveti kontrol edin',
        body: 'Kişiyi, maskeli alıcıyı, durumu ve son geçerliliği okuyun. Onay bekliyor durumu oluşturma adımının tamamlandığını gösterir.',
      },
    },
  },
  'member-invitation-review': {
    title: 'Üye davetini bağımsız incele',
    description:
      'Onay bekleyen daveti açın, hedefi ve alıcıyı bağımsız doğrulayın, ardından onaylayın.',
    steps: {
      queue: {
        title: 'İnceleme kuyruğunu kullanın',
        body: 'Kuyruk Onay bekliyor durumuyla açılır. Başka filtre seçildiyse bu duruma dönün.',
      },
      row: {
        title: 'İnceleyebileceğiniz daveti açın',
        body: 'İncelemeniz için işaretlenen satırı seçin. Satır yoksa bu kuyrukta uygun davet yoktur.',
        missing:
          'Bağımsız onayınızı bekleyen davet görünmüyor. Kuyruğu ve sonraki sayfayı kontrol edin.',
      },
      facts: {
        title: 'Tam hedefi kontrol edin',
        body: 'Kişiyi ve alıcıyı kendi doğrulamanızla karşılaştırın. Oluşturanın onayı tek başına yeterli değildir.',
      },
      method: {
        title: 'Doğrulamanızı kaydedin',
        body: 'Alıcıyı ve kişiyi şahsen kontrol ederken kullandığınız yöntemi seçin.',
        missing:
          'Bu kayıtta bağımsız onay kullanılamıyor. Davet onaylanmış, iptal edilmiş, süresi dolmuş veya sizin oluşturduğunuz davet olabilir; Onay bekliyor kuyruğuna dönün.',
      },
      reference: {
        title: 'Referansınızı ekleyin',
        body: 'Bağımsız kontrolün kurum referansını girin; kimlik belgesi eklemeyin.',
      },
      confirm: {
        title: 'Bağımsız kontrolü onaylayın',
        body: 'Tam kişiyi ve alıcıyı doğruladıktan sonra işaretleyin.',
      },
      approve: {
        title: 'Daveti onaylayın',
        body: 'Bilgiler eşleşiyorsa onaylayın. Durum değişir; davet kodu teslim edilmez ve e-posta gönderilmez.',
      },
      result: {
        title: 'Onay durumunu kontrol edin',
        body: 'Davetin artık teslime hazır olduğunu doğrulayın. Kod gösterilirken alıcı yeniden doğrulanmalıdır.',
      },
    },
  },
  'contract-publication': {
    title: 'Sözleşme sürümünü incele ve yayımla',
    description:
      'İncelemeye gönderilmiş sürümü denetleyin; yalnızca yetkili farklı bir inceleyiciyseniz yayımlayın.',
    steps: {
      contract: {
        title: 'İlgili sözleşmeyi açın',
        body: 'İnceleyeceğiniz sağlayıcı ve ödeyici sözleşmesini seçin.',
        missing:
          'Sözleşme görünmüyor. İlgili sağlayıcı veya ödeyici sözleşmesini arayın ya da okuma yetkinizi kontrol edin.',
      },
      version: {
        title: 'Gönderilmiş sürümü açın',
        body: 'İncelemede durumundaki sürümü seçin. Taslak önce yönetici tarafından gönderilmelidir.',
        missing:
          'Bu sözleşmede incelemede olan sürüm yok. Başka sözleşme seçin veya sürümün gönderilmesini bekleyin.',
      },
      status: {
        title: 'Sabitlenmiş sürümü inceleyin',
        body: 'Yayımlamadan önce durumu, geçerlilik tarihlerini, para birimini, fiyat listelerini ve fiyatları kontrol edin.',
      },
      publish: {
        title: 'Yayım onayını açın',
        body: 'Bu düğme yalnızca sürümü göndermeyen yetkili yayımlayıcıya görünür.',
        missing:
          'Yayımlama kullanılamıyor. Sürüm inceleme dışında olabilir veya gönderen kişi siz olabilirsiniz.',
      },
      confirm: {
        title: 'Yayımı onaylayın',
        body: 'Onay metnini okuyun, gerekirse inceleme yorumu ekleyin. Yayımlama sürümü geçerli kılar; önce tüm fiyatları doğrulayın.',
      },
      result: {
        title: 'Yayımlanmış durumu kontrol edin',
        body: 'İşlem bitince sürüm durumunun Yayımlandı olduğunu doğrulayın.',
      },
    },
  },
  'reimbursement-review': {
    title: 'Üye geri ödemesini incele',
    description:
      'Mali karardan önce makbuzu, tutarı, mükerrer uyarısını ve maskeli hesabı kontrol edin.',
    steps: {
      filter: {
        title: 'Gönderilen başvuruları bulun',
        body: 'Karar bekleyenleri görmek için durum filtresinde Gönderildi veya İncelemede seçin.',
      },
      row: {
        title: 'İnceleme bekleyen başvuruyu açın',
        body: 'Gönderilmiş başvuruyu açın. Satır yoksa diğer inceleme durumunu veya sonraki sayfayı deneyin.',
        missing: 'Bu filtrede gönderilmiş veya incelemede geri ödeme görünmüyor.',
      },
      facts: {
        title: 'Başvuru bilgilerini doğrulayın',
        body: 'Kişiyi, hizmeti, tarihi, talep tutarını, maskeli hesabı, makbuzu ve varsa mükerrer uyarısını kontrol edin.',
      },
      choice: {
        title: 'Kararı seçin',
        body: 'Tam onay, kısmi onay veya ret seçin. Kısmi onay ve ret gerekçe ister; kısmi onay tutar da ister.',
        missing:
          'Karar formu yok. Başvuru karara bağlanmış veya kendi dosyanız olabilir; Gönderildi ya da İncelemede durumundaki başvuruyu seçin.',
      },
      decide: {
        title: 'Kararı kaydedin',
        body: 'Kanıtları kontrol ettikten sonra tamamlanmış kararı gönderin. Kendi geri ödemenizi karara bağlayamazsınız.',
        missing:
          'Karar formu kullanılamıyor. Başvuru başka duruma geçmiş veya kendi dosyanız olabilir.',
      },
      result: {
        title: 'Yeni durumu kontrol edin',
        body: 'Ayrılmadan önce ortaya çıkan durumu ve onaylanan tutarı doğrulayın.',
      },
    },
  },
  'reimbursement-payment': {
    title: 'Geri ödeme ödemesini kaydet',
    description:
      'Onaylanmış başvuruyu bulun ve transfer düzenlendikten sonra ödeme referansını kaydedin.',
    steps: {
      filter: {
        title: 'Onaylı başvuruları bulun',
        body: 'Durum filtresinde Onaylandı, Kısmen onaylandı veya Ödeme talimatı verildi seçin.',
      },
      row: {
        title: 'Onaylı başvuruyu açın',
        body: 'Transferini kaydedeceğiniz başvuruyu açın.',
        missing: 'Bu filtrede onaylı veya ödeme talimatlı geri ödeme görünmüyor.',
      },
      facts: {
        title: 'Tutarı ve hesabı kontrol edin',
        body: 'Onaylanan tutarı ve maskeli hesabı gerçek ödeme talimatıyla karşılaştırın.',
      },
      reference: {
        title: 'Ödeme referansını girin',
        body: 'Ödeme sistemindeki gerçek transfer referansını girin.',
        missing:
          'Bu kayıtta ödeme kaydı kullanılamıyor. Ödenmiş veya artık onaylı durumda olmayabilir; onaylı bir başvuru seçin.',
      },
      pay: {
        title: 'Ödemeyi kaydedin',
        body: 'Yalnızca transfer mevcutsa kaydedin. Bu işlem başvuruyu ödendi olarak işaretler; transfer başlatmaz.',
      },
      result: {
        title: 'Ödeme durumunu kontrol edin',
        body: 'Başvuru akışında durumu ve ödeme referansını doğrulayın.',
      },
    },
  },
  'inpatient-medical-review': {
    title: 'Sağlık hizmetini tıbbi olarak incele',
    description:
      'Tıbbi inceleme kuyruğundaki hizmet talebini açın; ilgiliyse yatış dosyasının klinik bağlamını ve her kalemi inceleyin.',
    steps: {
      filter: {
        title: 'Tıbbi aşamadaki talepleri bulun',
        body: 'Tıbbi inceleme bekliyor durumunu seçin. Liste farklı kaynakları içerir; incelediğiniz dosyanın talebini açın.',
      },
      row: {
        title: 'İncelenecek talebi açın',
        body: 'İncelediğiniz dosyanın tıbbi inceleme bekleyen talebini seçin. Liste yatış kaynağını etiketlemez; ayrıntıda hizmet türünü ve klinik bağlamı doğrulayın.',
        missing:
          'Tıbbi inceleme bekleyen talep görünmüyor. Başka sayfayı kontrol edin veya sağlayıcı gönderimini bekleyin.',
      },
      status: {
        title: 'Aşamayı ve bağlamı kontrol edin',
        body: 'Tıbbi inceleme durumunu doğrulayın; tanıları, açıklamaları, hizmet tarihlerini, istisnaları ve önceki iadeleri inceleyin. Korumalı klinik erişimde amaç onayı gerekebilir.',
      },
      decision: {
        title: 'Her klinik kalemi karara bağlayın',
        body: 'Her kalemi klinik gerekçeyle onaylayın veya reddedin. Reddedilen kalem gerekçe kodu ister.',
        missing:
          'Bu kayıtta tıbbi kalem kararı kullanılamıyor. Aşama değişmiş, inceleme bitmiş veya kendi dosyanız olabilir; Tıbbi inceleme bekliyor kuyruğuna dönün.',
      },
      save: {
        title: 'Kalem kararlarını kaydedin',
        body: 'Tüm kalemleri tamamlayıp kaydedin. Bu adım son talep komutundan önce kalem kararlarını yazar.',
      },
      approve: {
        title: 'Son kararı açın',
        body: 'Her kalem karara bağlanınca talebi yeniden kontrol edip son onay penceresini açın. Kanıt gerektiriyorsa iade veya ret ayrı kararlardır.',
        missing:
          'Son onay kullanılamıyor. Tüm kalemleri tamamlayın veya talebin aşamasını kontrol edin.',
      },
      reason: {
        title: 'Karar gerekçesini girin',
        body: 'Kaydedilmiş kalem kararlarını tekrar inceleyip son karar için zorunlu gerekçe kodunu girin.',
      },
      confirm: {
        title: 'Son kararı onaylayın',
        body: 'Kararı gönderin ve durumun değişmesini bekleyin.',
      },
      result: {
        title: 'Talebin durumunu kontrol edin',
        body: 'Ortaya çıkan durumu ve her kalemin kaydedilmiş kararını doğrulayın.',
      },
    },
  },
};

function taskStep(
  copy: TaskCopy,
  key: string,
  target: string,
  kind: TourStep['advance']['kind'],
  route?: string,
  completionTarget?: string,
): TourStep {
  const entry = copy.steps[key]!;
  return {
    id: key,
    title: entry.title,
    body: entry.body,
    target,
    advance: { kind },
    ...(route ? { route } : {}),
    ...(completionTarget ? { completionTarget } : {}),
    ...(entry.missing ? { missing: entry.missing } : {}),
  };
}

/** Permission-filtered workflows; every target is a real visible control or result. */
export function backofficeHelpTasks(
  permissions: readonly string[],
  canManageTenantUsers = false,
  pathname = '',
): HelpTask[] {
  const copy = i18next.language.startsWith('en') ? en : tr;
  const has = (permission: string) => permissions.includes(permission);
  const task = (key: TaskKey, routes: string[], steps: TourStep[]): HelpTask => ({
    id: key,
    title: copy[key].title,
    description: copy[key].description,
    routes,
    steps,
  });
  const s = (
    key: TaskKey,
    stepKey: string,
    target: string,
    kind: TourStep['advance']['kind'],
    route?: string,
    completionTarget?: string,
  ) => taskStep(copy[key], stepKey, target, kind, route, completionTarget);
  const tasks: HelpTask[] = [];
  if (canManageTenantUsers && has('member.read') && has('member.manage')) {
    tasks.push(
      task(
        'member-invitation-create',
        ['/admin/member-invitations'],
        [
          s(
            'member-invitation-create',
            'search',
            '[data-tour="member-invitation-person-search"]',
            'input',
            '/admin/member-invitations',
          ),
          s(
            'member-invitation-create',
            'person',
            '[data-tour="member-invitation-person"]',
            'input',
          ),
          s('member-invitation-create', 'email', '[data-tour="member-invitation-email"]', 'input'),
          s(
            'member-invitation-create',
            'method',
            '[data-tour="member-invitation-method"]',
            'observe',
          ),
          s(
            'member-invitation-create',
            'reference',
            '[data-tour="member-invitation-reference"]',
            'input',
          ),
          s(
            'member-invitation-create',
            'confirm',
            '[data-tour="member-invitation-confirm"]',
            'input',
          ),
          s(
            'member-invitation-create',
            'create',
            '[data-tour="member-invitation-create"]',
            'click',
          ),
          s(
            'member-invitation-create',
            'result',
            '[data-tour="member-invitation-facts"]',
            'observe',
          ),
        ],
      ),
    );
    tasks.push(
      task(
        'member-invitation-review',
        ['/admin/member-invitations', '/admin/member-invitations/$invitationId'],
        [
          s(
            'member-invitation-review',
            'queue',
            '[data-tour="member-invitation-status"]',
            'observe',
            '/admin/member-invitations',
          ),
          s(
            'member-invitation-review',
            'row',
            '[data-tour="member-invitation-review-row"]',
            'click',
          ),
          s(
            'member-invitation-review',
            'facts',
            '[data-tour="member-invitation-facts"]',
            'observe',
          ),
          s(
            'member-invitation-review',
            'method',
            '[data-tour="member-invitation-review-method"]',
            'observe',
          ),
          s(
            'member-invitation-review',
            'reference',
            '[data-tour="member-invitation-review-reference"]',
            'input',
          ),
          s(
            'member-invitation-review',
            'confirm',
            '[data-tour="member-invitation-review-confirm"]',
            'input',
          ),
          s(
            'member-invitation-review',
            'approve',
            '[data-tour="member-invitation-approve"]',
            'click',
            undefined,
            '[data-tour="member-invitation-facts"]',
          ),
          s(
            'member-invitation-review',
            'result',
            '[data-tour="member-invitation-facts"]',
            'observe',
          ),
        ],
      ),
    );
  }
  if (has('contract.read') && has('contract.publish'))
    tasks.push(
      task(
        'contract-publication',
        ['/contracts', '/contracts/$contractId', '/contract-versions/$contractVersionId'],
        [
          s(
            'contract-publication',
            'contract',
            '[data-tour="contract-open"]',
            'click',
            '/contracts',
          ),
          s('contract-publication', 'version', '[data-tour="contract-review-version"]', 'click'),
          s('contract-publication', 'status', '[data-tour="contract-version-status"]', 'observe'),
          s('contract-publication', 'publish', '[data-tour="contract-publish-open"]', 'click'),
          s(
            'contract-publication',
            'confirm',
            '[data-tour="contract-publish-confirm"]',
            'click',
            undefined,
            '[data-tour="contract-version-status"]',
          ),
          s('contract-publication', 'result', '[data-tour="contract-version-status"]', 'observe'),
        ],
      ),
    );
  if (has('claim.financial.review')) {
    tasks.push(
      task(
        'reimbursement-review',
        ['/billing/reimbursements', '/billing/reimbursements/$reimbursementId'],
        [
          s(
            'reimbursement-review',
            'filter',
            '[data-tour="reimbursement-status-filter"]',
            'observe',
            '/billing/reimbursements',
          ),
          s('reimbursement-review', 'row', '[data-tour="reimbursement-review-row"]', 'click'),
          s('reimbursement-review', 'facts', '[data-tour="reimbursement-review-facts"]', 'observe'),
          s(
            'reimbursement-review',
            'choice',
            '[data-tour="reimbursement-decision-choice"]',
            'observe',
          ),
          s(
            'reimbursement-review',
            'decide',
            '[data-tour="reimbursement-decide"]',
            'click',
            undefined,
            '[data-tour="reimbursement-result-status"]',
          ),
          s(
            'reimbursement-review',
            'result',
            '[data-tour="reimbursement-result-status"]',
            'observe',
          ),
        ],
      ),
    );
    tasks.push(
      task(
        'reimbursement-payment',
        ['/billing/reimbursements', '/billing/reimbursements/$reimbursementId'],
        [
          s(
            'reimbursement-payment',
            'filter',
            '[data-tour="reimbursement-status-filter"]',
            'observe',
            '/billing/reimbursements',
          ),
          s('reimbursement-payment', 'row', '[data-tour="reimbursement-payment-row"]', 'click'),
          s(
            'reimbursement-payment',
            'facts',
            '[data-tour="reimbursement-review-facts"]',
            'observe',
          ),
          s(
            'reimbursement-payment',
            'reference',
            '[data-tour="reimbursement-payment-reference"]',
            'input',
          ),
          s(
            'reimbursement-payment',
            'pay',
            '[data-tour="reimbursement-pay"]',
            'click',
            undefined,
            '[data-tour="reimbursement-result-status"]',
          ),
          s(
            'reimbursement-payment',
            'result',
            '[data-tour="reimbursement-result-status"]',
            'observe',
          ),
        ],
      ),
    );
  }
  if (has('claim.read') && has('claim.medical.review'))
    tasks.push(
      task(
        'inpatient-medical-review',
        ['/claims', '/claims/$claimId'],
        [
          s(
            'inpatient-medical-review',
            'filter',
            '[data-tour="inpatient-claim-status-filter"]',
            'observe',
            '/claims',
          ),
          s('inpatient-medical-review', 'row', '[data-tour="inpatient-medical-row"]', 'click'),
          s(
            'inpatient-medical-review',
            'status',
            '[data-tour="inpatient-claim-status"]',
            'observe',
          ),
          s(
            'inpatient-medical-review',
            'decision',
            '[data-tour="inpatient-medical-decision"]',
            'input',
          ),
          s('inpatient-medical-review', 'save', '[data-tour="inpatient-save-decisions"]', 'click'),
          s(
            'inpatient-medical-review',
            'approve',
            '[data-tour="inpatient-claim-approve"]',
            'click',
          ),
          s('inpatient-medical-review', 'reason', '[data-tour="medical-claim-reason"]', 'input'),
          s(
            'inpatient-medical-review',
            'confirm',
            '[data-tour="medical-claim-confirm"]',
            'click',
            undefined,
            '[data-tour="inpatient-claim-status"]',
          ),
          s(
            'inpatient-medical-review',
            'result',
            '[data-tour="inpatient-claim-status"]',
            'observe',
          ),
        ],
      ),
    );
  if (has('claim.read'))
    tasks.push(
      task(
        'claim-inspect',
        ['/claims', '/claims/$claimId'],
        [
          s(
            'claim-inspect',
            'filter',
            '[data-tour="inpatient-claim-status-filter"]',
            'observe',
            '/claims',
          ),
          s(
            'claim-inspect',
            'row',
            '[data-tour="claim-results"]',
            'navigate',
            '/claims',
            '[data-tour="claim-detail-status"]',
          ),
          s('claim-inspect', 'status', '[data-tour="claim-detail-status"]', 'observe'),
        ],
      ),
    );
  // The user may open Help while already viewing a record. Begin at that record's real
  // controls instead of sending them back through the list and losing their place.
  const path = pathname.replace(/\/+$/, '') || '/';
  return tasks.map((entry) => {
    let first = 0;
    if (
      entry.id === 'member-invitation-review' &&
      /^\/admin\/member-invitations\/[^/]+$/.test(path)
    )
      first = 2;
    if (entry.id === 'contract-publication' && /^\/contracts\/[^/]+$/.test(path)) first = 1;
    if (entry.id === 'contract-publication' && /^\/contract-versions\/[^/]+$/.test(path)) first = 2;
    if (
      (entry.id === 'reimbursement-review' || entry.id === 'reimbursement-payment') &&
      /^\/billing\/reimbursements\/[^/]+$/.test(path)
    )
      first = 2;
    if (
      (entry.id === 'inpatient-medical-review' || entry.id === 'claim-inspect') &&
      /^\/claims\/[^/]+$/.test(path)
    )
      first = 2;
    return first ? { ...entry, steps: entry.steps.slice(first) } : entry;
  });
}
