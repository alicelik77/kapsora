# Müşteri-test yayını: operatör runbook'u

**Durum: `bioindex.net` dış sentetik hedefinde sınırlı, rol hesabı seçmeli demo erişimi açık; tam iş akışı ve kurumsal kabul bekliyor.** `20261110-review-desk-rc3` 04:08:04 UTC'de etkin, sağlık/readiness `ok`/`ready` ve üç uygulama hash'i eşleşiyor. 04:13 UTC salt-okunur gerçek sunucu kontrolü beş rol/54 görünüm geçti; engellenen iş yazımı, beklenmeyen tarayıcı hatası ve başarısız GET yoktu. Önceki finansal hizmet adı 403'ü tekrarlanmadı. [RC3 canlı kabul fişi](../../tmp/bioindex-deployment/rc3-activated-acceptance.json). Bu CelikPanel hedefi tek `app/bin/server` programını kullanır; altı ikili/systemd kurulumu, S3 veya `kapsora_app` runtime rolü bu hedef için geçerli güncel önkoşullar değildir.

Temel erişim kontrolünde 10 demo hesabının tamamında giriş, `/me`, kurum değiştirme, korumalı okuma ve çıkış geçti; parola değişimi zorlanmadı ve iş kaydı yazılmadı. İlk koşudaki 8 başarıya ek olarak, HTTP 429 alan son 2 hesap yaklaşık iki dakika sonra yeniden denenip geçti. Bu ayrı koşuların birleşik sonucu tam rol/iş akışı veya tarayıcı kabulü değildir. Makbuz: `tmp/bioindex-deployment/overnight-20261110-live-login-composed.json`.

Temel erişim kontrolünde 10 demo hesabında giriş, `/me`, kurum değiştirme, korumalı okuma ve çıkış geçti; parola değişimi zorlanmadı, iş kaydı yazılmadı. İlk koşuda 8 geçti, 2 hesap HTTP 429 aldı; yalnızca bu ikisi yaklaşık iki dakika sonra tekrar denenip geçti. Makbuz [`overnight-20261110-live-login-composed.json`](../../tmp/bioindex-deployment/overnight-20261110-live-login-composed.json) ayrı koşuları korur; bu, tam tarayıcı veya iş akışı kabulü değildir. Parola değiştirme tutarlılığı çalışması ayrıca yerel olarak tamamlandı: rapor 49 üst düzey / alt testlerle 157 test ve sıfır hata/atlama bildiriyor. Ayrıntılar [odaklı raporda](../delegation/I10-04-password-change-consistency-report.md) ve [yayın değerlendirmesinde](../delegation/I10-04-controlled-customer-test-release-assessment.md) yer alır.

## Önceki canlı kontrol — CelikPanel RC2 (10.11.2026 00:23 UTC)

Bu kayıt RC2'nin o tarihteki etkin sürüm/sağlık kontrolüdür. RC3 daha sonra yüklenip etkinleştirilmiş ve yukarıdaki güncel kontrolde doğrulanmıştır.

- Etkin sürüm: `20261109-demo-usability-rc2`, `app/bin/server`, 41,218,208 bayt; SHA-256 `b00bb8942204d59749d51d1551e2db6147a760e2023171f5bc58df0559f1ce12`.
- Paket/readback ve kaynak arşivi doğrulaması: [`demo-usability-closeout.json`](../../tmp/bioindex-deployment/demo-usability-closeout.json). Kaynak arşivi SHA-256 `db80dd00b00f0d98039f2dd600fae028901cfedbcfce032e45b21e2411266b3e`; güvenli açma ve kök derleme geçti.
- 10.11.2026 00:23:56 UTC canlı kontrolü: [`demo-usability-staging-live-check.json`](../../tmp/bioindex-deployment/demo-usability-staging-live-check.json) etkin sürümü, health `ok`, readiness `ready`, restart gerekmemesini ve Backoffice/Provider/Member varlık hash'lerinin sürümle eşleşmesini gösterir.
- Temel hesap erişimi: [`overnight-20261110-live-login-composed.json`](../../tmp/bioindex-deployment/overnight-20261110-live-login-composed.json) 10 demo hesabında giriş, `/me`, kurum değiştirme, korumalı okuma ve çıkışı kaydeder. 8 ilk deneme geçti; 2 HTTP 429 sonrası yaklaşık iki dakika bekleyip geçti. İş kaydı yazılmadı. Bu, tam rol senaryosu veya UI kabulü değildir.
- Profil: CelikPanel'de tek statik Linux amd64 `server` süreci; API, worker, scheduler ve üç SPA gömülü. Bu site için PostgreSQL 18, yerel özel dosya deposu ve ClamAV Unix soketi kullanılır. Ayrıntılar [bioindex sunucu kılavuzunda](../../BIOINDEX-SUNUCU-KURULUM.md).
- Kanıt build, aktarım, etkinleştirme, temel canlı durum ve demo hesaplarında temel erişimi doğrular. Parola değiştirme, iş akışı/yetki sınırları, yazma işlemleri, belge uçtan uca testleri ve tam kurumsal kabul henüz doğrulanmış değildir; sınırlı demo erişimi açıktır.
- Takvimli sağlık ödeme-mutabakat senaryosunun 30.10.2026 uygun günü geçti. [`pc05-calendar-20261110-readonly.json`](../../tmp/pc05-calendar-20261110-readonly.json) o gün için başarılı scheduler penceresi bulunmadığını ve sonucu `NOT_VERIFIED_NO_RECORDED_SUCCESS_ON_REQUIRED_DAY` olarak kaydeder. Senaryo için bu tarihli kanıt yoktur; bu durum genel demo erişimini engellemez.

## Tarihsel RC2 adayı (özel SFTP paketi)

- Sürüm: `20261018-test-rc2`
- Arşiv: `dist/customer-test/kapsora-customer-test-20261018-test-rc2.tar.gz` (42,317,657 bayt)
- SHA-256: `5889749aa658c80caad6a2b3e4dc779d6907fce63e99be3fa8ea5cbc11be4f92`
- İçerik: 26 payload dosyası (6 Linux ikilisi, 3 web uygulaması, 10 deploy dosyası)
- Kaynak makbuzu: 1,818 dosya; kaynak parmak izi build ile eşleşti. Build sırasında çalışma ağacı kirliydi.
- Arşiv doğrulaması ve paketli doğrulayıcı geçti; arşiv Windows üzerinde yerel olarak doğrulanıp stage edildi. Stage temizliği makbuzla doğrulandı.
- Altı Go çapraz derlemesi ile üç web uygulamasının TypeScript/Vite derlemeleri geçti; büyük chunk uyarısı kaydedildi.
- Yerel çalışma sonrasında API, Admin, Provider, Member, PostgreSQL, MinIO, ClamAV ve Mailpit sağlıklıydı; dinleyiciler değişmedi. Yeniden başlatma, migration veya seed yapılmadı.
- İlk yerel preflight sırasında Linux çalıştırması ve dış dağıtım yapılmadı; 2026-11-08 özel SFTP aktarımı aşağıda kayıtlıdır ve uygulama hâlâ etkinleştirilmedi.

Sonuçların makbuzları ve preflight kontrollerinin kapsamı [preflight raporunda](../delegation/customer-release-preflight-report.md) tutulur. Aday değişmezdir; yeni build için başka bir sürüm etiketi gerekir.

### Tarihsel RC2 hedef aktarımı: bioindex.net (2026-11-08)

Bu bölüm RC2 özel arşiv aktarımını kaydeder. Daha yeni CelikPanel RC1 binary'si `/3/app/bin/server` konumunda ayrı staged edilip readback doğrulanmıştır; RC2 arşivi geçmiş özel yüklemedir. Hiçbiri panelde etkinleştirilmedi. Hedef `alicelik.com.tr` yerine `bioindex.net` olarak güncellendi. HTTPS/Nginx
erişimi ve SFTP kimlik doğrulaması doğrulandı. RC2'nin manifesti ve 26 payload
dosyası (`/3/kapsora-release-20261018-test-rc2`) özel dizine yüklendi; 27 dosyanın
tamamı boyut/hash readback kontrolünden geçti. Bu özel yükleme dosyaların canlıya
alındığını veya uygulamanın çalıştığını göstermez; dış test yayını hazır değildir.
RC2 aktarım zamanındaki PostgreSQL bağlantısı `boston.celikhost.com:5432` üzerinde
zaman aşımına uğramıştı; sonraki kontrolde PostgreSQL 18.6 boş veritabanına erişim
başarılı oldu. RC2'nin yerel doğrulama, hash ve payload bilgileri yukarıda değişmeden
geçerlidir. Hedefteki erişim sınırları,
makbuzlar ve kalan operatör gereksinimleri [bioindex dağıtım runbook'unda](deploy-bioindex.md)
yer alır.

## Tarihsel customer-test arşiv RC1 makbuzu

Bu bölüm 2026-10-17 customer-test arşiv RC1 için tarihsel kayıttır. Bu eski RC1 paket içeriği yalnızca `--legacy-rc1` doğrulama kipinde kontrol edildi; bu kip kurulum için stage etmez. Bu makbuz 2026-11-08 tarihli güncel CelikPanel RC1 binary'sinden farklıdır.

Paket `scripts/release/Build-CustomerTestRelease.ps1` ile üretildi. Bu aday aşağıdaki PowerShell komutuyla üretildi:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/release/Build-CustomerTestRelease.ps1 -Version 20261017-test-rc1
```

Aynı sürüm etiketi üzerine yazılmaz; yeniden üretmek için yeni bir `-Version` seçin veya parametreyi kaldırın. Varsayılan çıktı dizini `dist/customer-test/`; `-Version` verilmezse üretici zaman damgalı sürüm kullanır. Doğrulanmış arşiv `dist/customer-test/kapsora-customer-test-20261017-test-rc1.tar.gz`, boyutu 42,312,719 bayt, SHA-256 değeri `06157d9ad547628af6606d4dc979731e0b7f79e45d0fc0b6789947dc872449da` şeklindedir. Arşivin yanındaki `.sha256` dosyasını ve arşiv içindeki manifesti de kontrol edin. Makbuz 25 payload dosyası (6 Linux ikilisi, 3 web uygulaması ve 9 deploy dosyası) kaydediyor. Kaynak envanteri 1,817 dosyaydı ve çalışma ağacı kirliydi; bu nedenle bu hash yalnızca bu makbuzdaki adayı tanımlar.

Üretici yardımcı testleri geçti, ScriptAnalyzer hata düzeyinde bulgu vermedi; `deploy/install.sh` için `bash -n` yalnızca sözdizimini doğruladı. Web derlemeleri başarılı oldu; büyük chunk uyarıları vardı. Makbuzda Linux çalıştırması ve dış dağıtım yapılmadığı açıkça kayıtlıdır. Windows arşivinden çıkarılan yükleyicinin çalıştırılabilir biti garanti edilmediğinden Linux hedefte yükleyiciyi `sudo bash deploy/install.sh <paket-arşivi>` biçiminde çağırın; kurulum adımlarını hedef makinenin Linux sürümü netleşince uygun dağıtım kılavuzuyla eşleştirin.

Doğrulanmış pakette aşağıdaki içerik bulunur:

| İçerik | Beklenen amaç |
|---|---|
| `bin/api`, `bin/worker`, `bin/scheduler`, `bin/migrate`, `bin/seed`, `bin/keygen` | Linux servis ve bakım ikilileri |
| `web/backoffice/`, `web/provider/`, `web/member/` | Sırasıyla `/`, `/portal/`, `/uye/` altında sunulan uygulamalar |
| `deploy/` | systemd ve reverse-proxy yapılandırmaları |
| manifest ve SHA-256 listesi | Dosya envanteri ile bütünlük kontrolü |

Önce arşivin SHA-256 değerini yanındaki `.sha256` dosyasıyla karşılaştırın. Ardından arşiv içindeki dosyaları `manifest.json` envanteriyle doğrulayın. Manifestte beklenen her dosyanın bulunduğunu, fazladan ya da eksik dosya olmadığını ve web derlemelerinin doğru temel yollarla üretildiğini kontrol edin. Herhangi bir uyuşmazlıkta bu adayı kurmayın; yeni ve sabitlenmiş paket üretimi isteyin. Var olan [tek sunucu kurulum kılavuzu](deploy-single-server.md) referans yerleşimi açıklar; hedef Linux sürümü netleşince adımları ona göre uygulayın.

Yerel kanıtlar `tmp/customer-test-release-preparation/` altındaki `helpers-receipt.json`, `build-receipt.json`, `archive-receipt.json` ve `closeout.json` dosyalarındadır. Son kontrolde kaynak parmak izi değişmedi; mevcut dört uygulama ve bağımlılıkların süreçleri korundu. Yeniden başlatma, migration veya seed yapılmadı.

## Kurulum öncesi paket preflight'ı

Linux hedefte Python 3 bulunmalıdır; doğrulayıcı standart kütüphane ile çalışır ve ağ erişimi kullanmaz. Arşivin SHA-256 özeti tek başına kaynağın güvenilir olduğunu kanıtlamaz. Beklenen özeti arşivden bağımsız, güvenilir bir kanaldan alın; varsayılan `.sha256` yan dosyasını veya operatöre ayrı iletilen özeti kullanın. Güvenilir beklenen özet yoksa bütünlük kontrolü kaynağı doğrulamış sayılmaz.

Yükleyici komutundan önce arşivi doğrulayın. Örnekler:

```sh
ARCHIVE=/path/to/kapsora-customer-test-VERSION.tar.gz
EXPECTED_SHA256=independently-delivered-64-hex-digest
python3 /path/to/reviewed-kapsora-source-checkout/deploy/verify_customer_test_release.py "$ARCHIVE"
python3 /path/to/reviewed-kapsora-source-checkout/deploy/verify_customer_test_release.py "$ARCHIVE" --sha256 "$EXPECTED_SHA256"
python3 /path/to/reviewed-kapsora-source-checkout/deploy/verify_customer_test_release.py "$ARCHIVE" --sha256-file /path/to/independently-delivered.sha256 --stage /var/tmp/kapsora-preflight-empty
```

Doğrulayıcı ve yükleyiciyi arşivden bağımsız, incelenmiş kaynak checkout'undan veya ayrıca teslim edilmiş güvenilir araçlardan çalıştırın. Doğrulanmamış arşivden betik çıkartıp çalıştırmayın.

Doğrulayıcı arşiv özeti, manifest şeması, tam payload dosya kümesi ve dosya boyutu/hash değerlerini; hedef platformu, gerekli dosya yollarını ve Linux ikililerini doğrular. Sınırlandırılmış güvenli açma denetimi yapar. `--stage` için önceden oluşturulmuş, boş, çağırana ait ve grup/genel yazmasına kapalı dizin verin. Başarısızlık, eksik veya fazla dosya ya da uyuşmayan hash durumunda yükleyiciyi çalıştırmayın; arşiv içeriği kurulu dosyalara yazılmadan ve servis işlemi yapılmadan preflight tamamlanmalıdır. Bu kontroller arşiv bütünlüğünü ve yapısını doğrular; imza veya yayıncı kimliği doğrulaması değildir.

Yükleyici doğrulamayı kendi içinde de çalıştırır. Yalnızca preflight başarılı olan aynı arşiv yolunu kurulumda kullanın; arşivi doğrulama ile kurulum arasında değiştirmeyin. Tam CLI ve hata sıralaması [kurulum kılavuzunda](deploy-single-server.md) açıklanır. RC2 sürüm etiketi, SHA-256 özeti ve doğrulama makbuzları bu runbook ile [preflight raporunda](../delegation/customer-release-preflight-report.md) kayıtlıdır.

## Hedef ortamı hazırlama

Hedef seçimi ve kurulum bioindex.net üzerinde tamamlanmıştır; bu site, kullanıcı tarafından seçilmiş dış sentetik müşteri-test hedefidir. Güncel kurulum profili tek statik Linux amd64 `app/bin/server` programı ve CelikPanel'dir; eski arşiv kurulumundaki altı ikili, systemd, üç servis, S3/MinIO ve `kapsora_app` koşulları bu hedefin güncel gereksinimleri değildir. Hedef sürüm ve temel canlı sağlık/hash kanıtı yukarıdaki kayıtta verilmiştir. Parola, anahtar veya bağlantı sırrı bu belgede tutulmaz.

Bioindex.net'in `/`, `/portal/` ve `/uye/` uygulama varlıkları hedef sürümle eşleşmiş ve readiness başarılı görülmüştür. Ayrıca temel rol hesabı oturum erişimi ayrı koşularla geçmiştir. Bu kanıtlar tüm rol akışlarını, iş komutlarını veya sağlık uçlarının dışarıya erişim sınırını doğrulamaz. Sınırlı demo için onaylı rol hesabı seçimi ve sözlü iletilen ortak demo parolası kullanılabilir; parolayı belgeye yazmayın. Yönetici yetkisini paylaşmayın.

Bu hedefin profili S3/MinIO yerine yerel özel dosya deposu ve ClamAV Unix soketi kullanır. Canlı readiness `ready` sonucu bağımlılıkların hazır olduğuna dair temel bir sinyaldir; katılımcı dosya yükleme/tarama/indirme yolculuğunun uçtan uca kabulü değildir. Belge akışı test kapsamına alınırsa yalnızca sentetik dosyalarla aynı bioindex.net hedefinde doğrulayın.

Test sorumlusu, planlı kontrollü yeniden başlatmadan sonra sentetik kayıtların ve gerekli belgelerin korunmasını, yedekten geri dönüş/sıfırlama adımlarını ve bunların sahibini ayrıca doğrulamalıdır. Bu adım için üretim verisi veya gerçek kişisel/sağlık/finans bilgisi kullanmayın.

## Katılımcı hesapları ve destek

Mevcut sınırlı demo, onaylı rol hesabı seçimi ve test sorumlusunun sözlü ilettiği ortak parola ile kullanılabilir; bu kapsam için kişi başına ayrı hesap önkoşulu yoktur. Parola bu runbook'a, ekran görüntüsüne veya hata raporuna eklenmez. Daha geniş resmi UAT planlanırsa kişi bazlı hesap, parola yenileme/sıfırlama, hata kanalı, destek sahibi ve test verisini sıfırlama yetkisini ayrıca belirleyin. Bu genişletilmiş test sahipleri henüz atanmış değildir.

Senaryo paketi sentetik kişi/kayıt kodlarını, başlangıç koşullarını, rolü, beklenen sonucu ve izin verilen yazma adımını içersin. Katılımcı hataları yalnızca sentetik kayıt kodu ve temizlenmiş ekran görüntüsüyle bildirsin. Parola, oturum çerezi, erişim anahtarı veya ham sağlık/finans verisi rapora eklenmez. M8 e-belge/fiskal ve M9 muhasebe/ERP entegrasyonları kapsam dışıdır.

## Genişletilmiş test ve kurumsal kabul kapısı

Mevcut sınırlı demo erişimi açıktır. Aşağıdaki kapı daha geniş kontrollü testin veya kurumsal kabulün tamamlandığını söylemeden önce değerlendirilmelidir; eksik maddeler mevcut onaylı örnek verili role hesabı demosunu engellemez. Sonuç, sürüm, ortam ve açık kusurlarla birlikte kaydedilmelidir.

- [x] Tarihli RC2 kontrolünde paket sürümü/hash'i, uzak geri okuma ve kaynak arşivi doğrulandı; ayrıntı `demo-usability-closeout.json` içindedir. Bu artık en son paket değildir.
- [x] 10.11.2026 00:23 UTC kontrolünde RC2'nin o anki etkin sürüm, üç uygulama hash'inin eşleştiği, health `ok`, readiness `ready` ve yeniden başlatma gerekmediği kaydedildi. Bu tarihli durum 01:56 UTC'de yüklenen, sonra etkinleştirilen RC3'ten öncedir; son kanıt yukarıdaki RC3 kabul fişindedir.
- [ ] Hedef HTTPS adresi, uygulama yolları, cookie/Origin/proxy ayarları ve dışarı açık olmayan sağlık uçları doğrulandı.
- [ ] Giriş/çıkış dışındaki parola değiştirme, tam rol okumaları, mutabık kalınan yazma yolculuğu ve yetki retleri bioindex.net'de doğrulandı. Temel rol oturumu erişimi ayrı demo hesaplarıyla yukarıdaki makbuzda geçti.
- [ ] Belge akışları kapsamdaki senaryolardaysa tarayıcıdan erişilebilir ön-imzalı yükleme/indirme, tarama ve temiz dosya akışı doğrulandı.
- [ ] Sentetik kayıtların kontrollü uygulama yeniden başlatmasından sonra korunduğu ve test verisini kurtarma/sıfırlama adımı bioindex.net operatörünce doğrulandı.
- [ ] Genişletilmiş UAT kapsamı için gerektiğinde kişi bazlı hesaplar, destek/hata kanalı, destek ve reset sahipleri ile bilinen sınırlamalar belirlendi.
- [ ] Test sorumlusu genişletilmiş kabul kararını ve sınırlamaları kaydetti. Bu karar mevcut sınırlı demo erişiminin açılmasıyla aynı şey değildir.

Manuel uçtan uca UI yürüyüşü tamamlanmış kabul edilmez. 30 Ekim sağlık takvimi senaryosu için başarılı scheduler penceresi kaydı bulunmadı; makbuzdaki sonuç `NOT_VERIFIED`, tarih gelecekte beklenmiyor. M8/M9, tam WP-I10-05 kabulü, imzalı kurumsal UAT, üretim kullanımı ve kapsamlı olağanüstü durum tatbikatı mevcut sınırlı demoda tamamlanmış sayılmaz.
