# Kontrollü müşteri testi kılavuzu

## Güncel ortam ve kanıt durumu — 11.11.2026

### Customer-demo closure candidate

The last definitively verified active candidate was `20261111-demo-closure-rc1` at 16:46 UTC; it passed health/readiness, three-asset hash checks, hosted E API operations, document-byte delivery, and the 17-role read regression. A later read-only check found terminal work in the operational overdue view, reopening E. The rc2 filter fix passed native/mock/typecheck/lint, static Linux build, extracted-source rebuild, and smoke, and was uploaded with byte readback. The latest staging check reports health/readiness `ok`/`ready`, `activeVersion=null`, and `restartRequired=true` because rc1 and rc2 share frontend asset hashes; it does not establish rc2 activation. The user restart and hosted filter regression remain pending. See the [acceptance report](../delegation/demo-closure-active-acceptance-20261111.md) and [closure evidence index](../plan/customer-demo-closure-index-20261111.md).

The document/storage aggregate recorded one HTTPX translation failure and six skips; the catalog was fixed and the separate full HTTPX package passed. Two Windows-skipped filesystem tests subsequently passed on Linux; four live-service skips remain.

### Previous active-release checkpoint — 11.11.2026 14:42 UTC

At this earlier checkpoint, `20261111-worklist-actions-rc1` was active; the live check then reported health/readiness `ok`/`ready`, matching asset hashes for all three apps, and `restartRequired=false`. The help-panel-rc2 and worklist verification are historical evidence: [earlier live check](../../tmp/bioindex-deployment/worklist-actions-rc1-staging-live-check.json), [worklist report](../delegation/worklist-escalated-actions-20261111.md). The current active release is recorded in the candidate checkpoint above.

Bu sürüm, RC8'de tamamlanan müşteri kabul temel çizgisine yardım geliştirmelerini ekler. Önceki kabul kapsamı [doğrulama tablosunda](../delegation/customer-test-validation-20261111.md), yeni yardım kontrolleri [yardım paneli raporunda](../delegation/help-panel-20261111.md) bulunur. Tarihsel yükleme makbuzunun STAGED olması yükleme anını ifade eder; güncel durum ACTIVE_VERIFIED'dır.

The latest active release reran allowed/refused reads for all 17 canonical roles (18 tests); [current log](../../tmp/full-acceptance-20261110/final-closure-current-17-roles.log) and [exit code](../../tmp/full-acceptance-20261110/final-closure-current-17-roles.exit) record success. The RC8 role run and RC2 five-role/58-view run remain complementary earlier evidence. The owned inpatient flow and recorded synthetic cost/capacity reconciliations passed. These are bounded synthetic receipts; they do not prove every role write flow or every possible variant. No real people or customer records were used in live acceptance. Invitation delivery was manual; real email, external accounting integration, and backups are outside this evidence.

## Sayfa yardımı

Sayfa yardımını şu şekilde kullanabilirsiniz:

- Üst çubuktaki **Yardım** düğmesine basın. Sağdan açılan panelde sayfanın amacı, alan açıklamaları ve ilgili işlem rehberleri bulunur. Panel kendi içinde kayar; sayfanın başlığını veya listesini aşağı itmez. Kapatma düğmesi, Escape tuşu veya panel dışına basarak kapatabilirsiniz.
- Sayfayla ilgili işlem rehberini seçerek ekrandaki gerçek kontrollere odaklanan turu başlatabilirsiniz. Diğer uygun görevler **Diğer rehberler** bölümünde kapalı tutulur.
- İlk kullanım turunu atlayabilirsiniz. Daha sonra üst çubuktaki **Yardım** düğmesinden ilgili görevi veya **Genel tanıtımı yeniden göster** seçeneğini açabilirsiniz. İlk tur tercihi tarayıcıda kullanıcı, kurum, uygulama ve tur sürümüne göre tutulur.
- Yardım çekmecesindeki işlem kılavuzları yalnızca mevcut izin ve kuruma uygun görevleri gösterir; kılavuzlar ekrandaki gerçek kontrolleri hedefler. Bir kayıt ekranındaysanız kılavuz o bağlama göre başlayabilir.
- Yardım çekmecesini açmak, rehberi okumak veya tur adımlarını izlemek tek başına iş kaydı oluşturmaz ya da değiştirmez. Kılavuzdaki gerçek iş düğmesine basmak, formu gönderip onaylamak veya başka bir iş kontrolünü kullanmak normal ürün işlemini çalıştırabilir. Yalnızca size atanmış sentetik senaryoda ilerleyin; işlemin etkisini anlamıyorsanız düğmeye basmadan test sorumlusuna danışın.

Testler yalnızca ayrılmış sentetik kayıtlarda yürütülür. Onaylanmış senaryonun gerektirdiği sentetik kişi, davet, hak, talep ve konaklama kayıtları oluşturulabilir veya değiştirilebilir. Gerçek kişileri, ortak demo kayıtlarını veya başka senaryolara ayrılmış kayıtları değiştirmeyin.

## Temel rol akışları

Test sorumlusu her katılımcıya senaryo kodunu, kullanılacak sentetik kaydı, uygulama ve rolü, izin verilen işlemleri ve beklenen sonucu bildirir. Yalnızca atanmış kayıt ve rol kapsamındaki işlemleri yapın.

| Rol | Adımlar | Beklenen sonuç |
|---|---|---|
| Kurum yöneticisi | Atanmış senaryoda program, plan, hak veya kişi ayarlarını inceleyin. Senaryo bir değişiklik istiyorsa yalnızca ayrılmış sentetik kayıtta uygulayın. | Yalnızca izinli kurum kapsamı görünür; değişiklik senaryodaki beklenen sonuçla eşleşir. |
| Sağlayıcı | Atanmış sentetik üyeyi açın; senaryoda varsa hizmet veya konaklama talebini başlatın. Belge yükleme adımı varsa sentetik dosya kullanın ve tarama sonucunu bekleyin. | Talep doğru kurum ve sağlayıcı kapsamındadır. Tarama tamamlanmadan belge gönderimi bitmez. |
| Sağlık veya mali incelemeci | Kuyrukta yalnızca atanmış kaydı açın. Senaryo izin veriyorsa inceleme kararını kaydedin. Kendi oluşturduğunuz kaydı karara bağlamayın. | Yetkili kayıt açılır; yetkisiz kayıt ve kendi kaydınız için karar reddedilir. Sağlık ve mali bilgiler ilgili rollerle sınırlı kalır. |
| Üye | Kendi sentetik hesabında hak, kullanılabilir, ayrılmış ve tüketilmiş miktarları inceleyin. Senaryo içeriyorsa geri ödeme veya konaklama talebini ve sentetik makbuzu kullanın. | Yalnızca kendi üyelik ve hakları görünür; başka kişinin kaydı açılmaz. |

## Yeni üyeyi manuel davet etme

Bu akış RC6 hosted onboarding kabul testinde tamamlandı ve sonlu kabul temel çizgisinin parçasıdır. Kanıt, RC6 üzerinde sentetik hesaplarla yürütülen testtir; davet teslimi manuel moddaydı, e-posta gönderilmedi ve e-posta adresi doğrulanmadı. Daveti alan kişinin kimliği kurumun ayrı süreciyle doğrulanmalıdır. Gerçek müşteri davetini yalnızca atanmış senaryo ve mevcut kurum yetkilendirme süreci kapsamında ele alın.

1. **Davet hazırlayan:** Yönetim uygulamasında atanmış kurum içindeki doğru sentetik kişiyi seçin. Kişi hedefini ve erişim amacını doğrulayın; istenen kimlik doğrulama beyanını ve manuel teslimat yöntemini girin. Komut için güncel oturum ve istenen adımlarda parola ile yeniden doğrulama gerekir.
2. **Bağımsız onaylayan:** Davet hazırlayandan farklı bir kullanıcı davetin aynı kişi ve teslimat amacı için olduğunu bağımsız olarak kontrol eder, kendi doğrulama beyanını verir ve onaylar. Her iki kullanıcı da hedef kişi için gerekli kişi yönetimi yetkisine ve kurum yönetimi yetkisine sahip olmalıdır. Tek başına kurum yöneticisi yetkisi yeterli değildir; aynı kullanıcı daveti hazırlayıp onaylayamaz.
3. **Güvenli teslim:** Onaydan sonra yetkili kullanıcı, uygulamanın sağladığı tek kullanımlık davet bilgisini kurumun onaylı güvenli kanalından alıcıya iletir. Davet kodunu bu kılavuza, hata kaydına veya herkese açık bir kanala yazmayın. Kodun süresi dolduğunda ya da yeni kod üretildiğinde eski kod kullanılmamalıdır.
4. **Alıcının kabulü:** Alıcı davet kabul ekranında amacı inceler, kendi onayını verir ve kendi parolasını belirler. Kabulden sonra yalnızca kendisine bağlanan sentetik kişi kaydına erişebildiğini doğrular. Başka bir kişinin kaydına erişim reddedilmelidir.

Onaylayan kullanıcıların kimlikleri veya hesapları bu kılavuzda belirtilmemiştir. Test sorumlusu, gerekli iki yetkiyi mevcut yetkilendirme süreciyle taşıyan ayrı kullanıcıları ve ayrılmış sentetik senaryoyu sağlamadan bu akış başlatılamaz. RC6 hosted kabul makbuzu parola değiştirme ve eski parolanın reddini başarılı olarak kaydeder; bu sonuç canlı müşteri hesabında değişiklik yapma talimatı değildir. Ayrıntı için [hosted onboarding tamamlanma kaydına](../delegation/hosted-onboarding-completion-20261110.md) bakın.

## Ortak güvenlik ve veri kuralları

- Kendi kaydınızı inceleme veya karara bağlama kısıtını aşmayın.
- Gerçek kişi, sağlık, iletişim, parola, oturum çerezi veya erişim kodu eklemeyin.
- Başarısız veya beklenmeyen sonuçta aynı işlemi tekrar tekrar göndermeyin; önce senaryo sorumlusuna bildirin.
- Hata raporunda parola, çerez, davet kodu, ham sağlık veya finans verisi bulunmamalıdır. Ekran görüntüsünde kişisel ve gizli değerleri kapatın.
- Yetkisiz erişim, beklenmeyen kayıt/tutar değişikliği veya başka bir kişinin verisinin görünmesi durumunda testi durdurun.

## Hata bildirimi

```text
Senaryo kodu:
Ortam ve etkin sürüm:
Tarih-saat (UTC):
Uygulama ve rol:
Sentetik kayıt kodu:
Tekrarlama adımları:
Beklenen sonuç:
Görülen sonuç / hata kodu:
İş akışına etkisi:
Güvenli ekran görüntüsü (varsa):
```

Bir senaryo yalnızca beklenen sonucu verdiğinde, yetki sınırları korunduğunda ve başarısız işlemler beklenmeyen kayıt veya tutar değişikliği yaratmadığında PASS sayılır. Etkin sürüm kontrolü tek başına iş akışının kabul edildiğini göstermez.
