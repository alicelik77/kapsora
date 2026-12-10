# bioindex.net müşteri demosu

## Güncel durum — continuation-rc1 etkin; hosted salt-okunur kabul geçti

10.11.2026 **04:45:16 UTC**'de (`07:45:16` Türkiye) `20261110-continuation-rc1` dosyası CelikPanel'de `bioindex.net → app/bin/server` konumuna yüklendi. İzin `755`; boyut `41.246.880` bayt; tam geri okuma doğrulandı ve önceki programın geri dönüş kopyası korundu. Yükleme yalnızca program dosyasını değiştirdi; genel web dizini, ortam değişkenleri ve veritabanı değişmedi.

Kullanıcının yeniden başlatmasının ardından **10.11.2026 07:10:21 UTC** kontrolünde etkin sürüm `20261110-continuation-rc1`; sağlık/readiness `ok`/`ready`, demo parolası modu etkin, üç uygulamanın varlık hash'leri eşleşiyor ve `restartRequired: false`. Önceki 04:45 kontrolü RC3 etkin ve yeniden başlatma bekliyor durumunu tarihsel olarak kaydeder. [Güncel etkin sürüm kontrolü](../../tmp/bioindex-deployment/continuation-staging-live-check.json), [paket doğrulama](../../tmp/bioindex-deployment/continuation-panel-package-verification.json), [Linux açılış kontrolü](../../tmp/bioindex-deployment/continuation-panel-linux-smoke.json), [tam geri okuma yükleme makbuzu](../../tmp/bioindex-deployment/continuation-panel-upload-receipt.json), [manifest](../../dist/celikpanel/20261110-continuation-rc1/manifest.json).

10.11.2026 hosted salt-okunur kabulü RC1 için **5/5 rol ve 58 masaüstü/telefon görünümünde geçti**. Dört ek finansal görünüm tenant kapsamlı mutabakat geçmişi ve dışa aktarma listesini içerdi. Engellenen istek, beklenmeyen tarayıcı hatası veya başarısız gözlenen GET yoktu; giriş öncesi oturum yok yanıtları ayrı sınıflandırıldı. Bu, salt-okunur gezinme ve erişim kanıtıdır; dışa aktarma indirme davranışını, karar/ödeme/yazma işlemlerini, belge uçtan uca akışı veya kurumsal UAT'ı kanıtlamaz. [RC1 hosted kabul makbuzu](../../tmp/bioindex-deployment/continuation-activated-acceptance.json), [koşu günlüğü](../../tmp/bioindex-deployment/continuation-activated-readonly.log), [güncel canlı sürüm kontrolü](../../tmp/bioindex-deployment/continuation-staging-live-check.json), [birleşik kapanış makbuzu](../../tmp/bioindex-deployment/continuation-closeout.json).

Önceki RC3, 04:13:10 UTC'de gerçek sunucuda beş rol ve 54 masaüstü/telefon görünümünde salt-okunur kabulden geçmişti; engellenen iş yazımı, beklenmeyen tarayıcı hatası veya başarısız GET yoktu. Bu, **RC3'e** ait kanıttır ve yeni RC1'i kabul etmez. [RC3 kabul fişi](../../tmp/bioindex-deployment/rc3-activated-acceptance.json).

**RC3 doğrulaması:** 172 dosyada 1.287/1.287 frontend testi; yerel liste/para tarayıcı kontrolü 3/3 ve örnek üç rol için yardım/başlangıç gezintisi 16/16 geçti. Sekiz workspace typecheck ve hedefli biçim kontrolü geçti; ESLint düzeltme dosyalarında ayrıca doğrulandı. Linux statik program, kaynak arşivinden derleme, üç gömülü arayüz, hazır olmayan API için 503, veritabanı/tarama hizmeti yokken sağlık denetimi ve SIGTERM kapanışı geçti. İlk tam Vitest koşusundaki üç hata yalnızca test örneği ve eski başlık beklentilerinde düzeltildi. Gerçek sunucu kabulü yukarıda kayıtlıdır; tam kurumsal UAT, iş yazımları, belge uçtan uca ve kapasite/kurtarma kabulü ayrı kalır. Sonraki C1/C2 yerel değişiklikleri RC3'e dahil değildir.

### Tarihsel canlı durum — RC2, 10.11.2026 00:23 UTC

09.11.2026 21:59'da (Türkiye) `20261109-demo-usability-rc2` paketi `app/bin/server` yoluna yüklendi; izin `755`, 41218208 bayt ve tam geri okuma SHA-256 doğrulandı. Üye geri ödemelerinde istenen ve onaylanan tutarlar ayrıldı; eski kayıtlara ulaşma, hata sonrası yeniden deneme ve durumun sonraki adımı eklendi. Sağlayıcı başvuru ve vaka listelerinde durum/sayfa bağlamı korunur; telefon görünümü ve vaka bölümlerine doğrudan geçiş iyileştirildi. Belge doğrulaması başarısızken gönderim kapalı kalır. Yardım mevcut düğmeler ve işlem sırasıyla eşleştirildi; yardım kapanınca klavye odağı geri döner, tur açıldığında odağı çalmaz. Ay başı hakediş tarihi ve başarısız iş bırakma geri bildirimi düzeltildi. **10.11.2026 00:23:56 UTC** canlı kontrolünde `20261109-demo-usability-rc2` etkin sürüm olarak görüldü; sağlık `ok`, readiness `ready`, üç uygulamanın varlık hash'leri eşleşiyor ve yeniden başlatma gerekmiyor. Mali kurallar ve erişim sınırları korunmuştur.

RC2 paket/build ve tarihli stage makbuzu: `tmp/bioindex-deployment/demo-usability-closeout.json`. 00:23 UTC'deki eski canlı sürüm/varlık kontrolü: `tmp/bioindex-deployment/demo-usability-staging-live-check.json`. Temel hesap erişim kontrolü: `tmp/bioindex-deployment/overnight-20261110-live-login-composed.json` (8 ilk deneme, 2 rate-limit sonrası ayrı tekrar; iş kaydı yazılmadı). Güncel RC3 kontrolü yukarıdaki kayıtlardadır. Kullanıcı kontrol listesi: `docs/plan/customer-demo-rehearsal-20261109.md`.

## Önceki paket: hakediş ve fatura gezinmesi (rc2 öncesi)

09.11.2026 20:59'da (Türkiye) `20261109-billing-guidance-rc1` ara paketi yüklendi ve geri okuması doğrulandı. Bu paket hakedişte seçili dosyanın onay/ödeyici/üye tutarlarını dönem toplamlarından ayırdı; fatura listesindeki URL filtre/sayfa bağlamını ve hazırlık kontrollerini korudu. O sırada yeniden başlatma bekleniyordu; bu ara paket daha sonra aktif `20261109-demo-usability-rc2` ile yerini aldı.

Doğrulama: `tmp/bioindex-deployment/billing-guidance-closeout.json`.

## Önceki paket: sağlayıcı talep takibi (rc2 öncesi)

09.11.2026 20:31'de (Türkiye) `20261109-provider-followup-rc1` ara paketi yüklendi ve geri okuması doğrulandı. Sağlayıcı listesine durum filtresi, sayfalama ve telefon kartları eklendi; talep detayındaki belge, taslak ve hizmet adımları ayrıldı. O sırada yeniden başlatma bekleniyordu; bu ara paket daha sonra aktif `20261109-demo-usability-rc2` ile yerini aldı.

Doğrulama: `tmp/bioindex-deployment/provider-followup-closeout.json`.

## Önceki paket: iş listesi ve talep inceleme (rc2 öncesi)

09.11.2026 20:11'de (Türkiye) `20261109-task-review-rc1` ara paketi yüklendi ve geri okuması doğrulandı. İş listesinde inceleme/üstlenme ayrımı ile telefon kartları; talep incelemesinde durum kısayolları ve gerçek bölüm bağlantıları eklendi. O sırada yeniden başlatma bekleniyordu; bu ara paket daha sonra aktif `20261109-demo-usability-rc2` ile yerini aldı.

Doğrulama ve ekran kanıtları: `tmp/bioindex-deployment/task-review-closeout.json`.

## Önceki paket: işlem yönlendirmesi (rc2 öncesi)

09.11.2026 19:21'de (Türkiye) `20261109-workflow-guidance-rc2` ara paketi yüklendi ve geri okuması doğrulandı. Ana sayfa ve icmal yönlendirmesi güncellendi; karar kaydı ile icmalin kararlaştırılması ayrı kullanıcı işlemleri olarak kaldı. O sırada yeniden başlatma bekleniyordu; bu ara paket daha sonra aktif `20261109-demo-usability-rc2` ile yerini aldı.

58 odaklı test ve 6 tarayıcı senaryosu geçti. Kaynak arşivinden derleme, statik Linux dosyası ve açılış/kapanış doğrulandı. Kanıt: `tmp/bioindex-deployment/workflow-guidance-closeout.json`.

## Önceki paket: arayüz yenilemesi (rc2 öncesi)

09.11.2026 17:33'te (Türkiye) `20261109-workspace-redesign-rc2` ara paketi yüklendi ve geri okuması doğrulandı. Gruplanmış menü, role uygun hızlı işlemler ve mobil menü iyileştirmeleri bu paketteydi. O sırada panel bağlantısı kullanılamadığından yeniden başlatma yapılamamıştı; paket daha sonra etkinleştirildi ve aktif `20261109-demo-usability-rc2` ile yerini aldı.

Kanıt: `tmp/bioindex-deployment/workspace-redesign-closeout.json`. 150 odaklı test, son 11 ekran/tur senaryosu ve 3 giriş/kurum senaryosu geçti. Statik Linux dosyası, kaynak arşivinden derleme ve süreç açılış/kapanışı doğrulandı.

## Önceki paket: ekran üzerinde işlem rehberi (rc2 öncesi)

9 Kasım 2026 saat 15:40'ta (Türkiye) `20261109-contextual-tour-rc2` tek dosya ara paketi yüklendi ve geri okuması doğrulandı. Yeni tur gerçek alan ve düğmeleri vurgular; telefon yerleşimleri ve Yardım'a geçiş denetlenmiştir. O sırada yeniden başlatma bekleniyordu; tur daha sonra etkinleştirilerek aktif `20261109-demo-usability-rc2` sürümüne dahil edildi. [Güncel talimat ve kanıt](../../BIOINDEX-TANITIM-TURU.md).

## Önceki sürüm: metin kartlı tanıtım turu

9 Kasım 2026 saat 14:54 (Türkiye): `20261109-onboarding-rc2` etkinleştirildi. Üç uygulamanın canlı JavaScript/CSS dosyaları paketle birebir eşleşiyor; sağlık/hazır olma ve yönetici/sağlayıcı/üye giriş kontrolleri başarılı. Kullanıcı/kurum/uygulama bazında atlanabilir başlangıç turu ve Yardım'dan yeniden başlatma eklendi. 73 odaklı test ve 9 tarayıcı senaryosu başarılı. Yeni ortam değişkeni veya veritabanı ayarı yoktur. [Talimat ve doğrulama](../../BIOINDEX-TANITIM-TURU.md).

## Önceki sürüm: demo seçicisi ve ilk veri hazırlığı

`20261109-panel-demo-rc3` paketi `app/bin/server` yoluna yüklendi. İzin `755`; boyut 40964256 bayt; SHA-256 `9684e8e0bc74a168137dbef372c2dd77ccfc80caf4bb893b74eb14221e9d0fbf` sunucudan tam geri okumayla doğrulandı. Önceki program `/3/app/bin/server.rollback-20261109-panel-demo-rc1` yolunda korundu.

Demo seçicisi yönetim, sağlayıcı ve üye girişlerinde sunucunun açık demo ayarıyla gösterilir. Normal yayınlarda kapalı kalır. Örnek hesaplar, kurumlar ve işlem senaryoları ilk açılışta hazırlanır. Yarım kalan hazırlık devam eder; tamamlanmış hazırlık parola ve yetkileri yeniden yazmaz. Mevcut dolu, demo olarak işaretlenmemiş veritabanı reddedilir.

Native PostgreSQL ve Local dosya deposunda ilk hazırlık, anahtarsız mod, ortak parolayla yönetici/sağlayıcı/üye girişi, kurum seçimi, yetkili API erişimi ve kesinti sonrası devam testleri geçti. İlk girişte parola değiştirme zorunluluğu yoktur. Üç arayüz derlemesi, UI testleri, Go kontrolleri, statik Linux paketi, kaynak arşivinden derleme ve SIGTERM kapanışı doğrulandı.

Kullanıcı demo ayarlarını kaydedip programı yeniden başlattı. 9 Kasım 2026 saat 14:12 (Türkiye) itibarıyla on demo hesabının tamamında ortak parolayla canlı giriş, kurum seçimi, oturum gerektiren API erişimi ve çıkış doğrulandı. İlk kontroldeki parola uyuşmazlığı, sadece kurulum kaydıyla sahipliği doğrulanan on demo hesabında tek işlemli, denetim kayıtlı parola düzeltmesiyle giderildi. Örnek veriler ve yetkiler korundu; yeniden kurulum yapılmadı. Son iki otomatik giriş hız sınırına takıldı, bekleme sonrası geçti; korumalar değiştirilmedi. Kullanım: [demo açılış talimatı](../../BIOINDEX-DEMO-ACILIS.md). Güncel kanıt: `tmp/bioindex-deployment/demo-password-recovery-closeout.json`; paket kanıtı: `tmp/bioindex-deployment/demo-shared-panel-closeout.json`.

## Önceki dağıtım kayıtları

# bioindex.net müşteri-test dağıtımı

## Güncel durum: isteğe bağlı alan şifreleme (9 Kasım 2026)

`20261109-panel-crypto-rc1` paketi `app/bin/server` yoluna yüklendi ve sunucudan tam geri okumayla doğrulandı. İzin `755`; boyut 40571040 bayt; SHA-256 `7ca3c0ca501fce1abc10ab06e8f48d8aecdd99494dae5a9e89e8a2aa064aaad0`.

`KAPSORA_FIELD_ENCRYPTION_ENABLED` varsayılan `true` değerindedir. Yeni veritabanında `false` seçilirse master key gerekmez. Cookie imzalama anahtarı her iki durumda gerekir. Mevcut veritabanını modlar arasında dönüştürme uygulanmadı; yanlış mod veya yanlış veri anahtarı başlangıçta reddedilir.

Önceki program `/3/app/bin/server.rollback-20261109-panel-local-rc2` yolunda korundu. Bu eski program şifreleme kapalı veritabanıyla kullanılamaz. Sunucudaki ayarlar, anahtarlar ve veritabanı değiştirilmedi; panelde etkinleştirme yapılmadı. Yükleme, müşteri test sitesinin hazır olduğu anlamına gelmez.

Kurulum için [güncel sunucu talimatını](../../BIOINDEX-SUNUCU-KURULUM.md) kullanın. Kanıtlar `tmp/bioindex-deployment/crypto-panel-closeout.json` dosyasında. Şifreleme ve geçiş testleri geçti; geniş native API koşusu 10 dakika sınırına takılınca kalan 44 test ayrı çalıştırıldı ve geçti. Linux açılış/kapanış, üç arayüz derlemesi ve kaynak arşivinden yeniden derleme doğrulandı.

## Önceki dağıtım kaydı

# bioindex.net müşteri-test dağıtımı

## Güncel durum (2026-11-09)

Güncel paket `20261109-panel-local-rc2` tek statik Linux amd64 `server` dosyasıdır.
API, worker ve scheduler aynı süreçte çalışır. Son kullanıcı talimatı uygulanmıştır:
yerel özel disk deposu, ClamAV Unix soketi ve migration/runtime için mevcut tek
PostgreSQL kullanıcısı. S3, `kapsora_app`, yönetici SQL işlemi veya TCP 3310 gerekmez.

SFTP aktarımı `app/bin/server` (jail içinde `/3/app/bin/server`) hedefine tamamlandı.
Dosya izni `755`; 40,538,272 bayt ve SHA-256 `a79f41c32cf406ff7611b1c14fa7ad1ec340cd76250c31aae173490d1954610f`
sunucudan tam geri okuma ile doğrulandı. Önceki ikili
`/3/app/bin/server.rollback-20261108-panel-rc1` yolunda korundu. Public dizin değiştirilmedi.

Tam kaynak arşivi ve derleme çıktısı `dist/celikpanel/20261109-panel-local-rc2/` altındadır.
Kaynak arşivi ayrı klasöre açılıp kök `go build` komutuyla yeniden derlendi.
Linux'ta veritabanı ve ClamAV yokken `/health`, üç gömülü arayüz ve SIGTERM kapanışı
doğrulandı. Seçili gerçek PostgreSQL migration/RLS, belge yetkisi ve yeniden deneme
testleri; kaynak paketlerinin Go testleri ve üç üretim arayüzü derlemesi geçti.
Vite'ın paket boyutu uyarıları derlemeyi engellemedi.

Asistan panelde etkinleştirme yapmadı: tarayıcı erişim sunucusu ve native pencere
bağlantısı yeniden başlatma sonrasında da kullanılamadı. Bu adımda uzak veritabanına
migration veya seed uygulanmadı. Panel ortam değişkenleri/etkinleştirme, ilk hesaplar
ve örnek veriler ile hedefte gerçek ClamAV/EICAR ve müşteri kabul akışları bekliyor.
Yükleme, müşteri test sitesinin hazır olduğu anlamına gelmez.

Kurulum, gizli değer içermeyen ortam değişkeni listesi ve yayın sonrası kontroller:
[CelikPanel kılavuzu](deploy-celikpanel.md).

Kanıt: `tmp/bioindex-deployment/local-panel-closeout.json`,
`local-panel-upload-receipt.json`, `local-panel-package-verification.json`,
`local-panel-linux-smoke.json`, `local-panel-source-go-tests.log`.

## Önceki sürümlerin tarihsel kayıtları

Aşağıdaki kayıtlar eski RC1/RC2 dağıtımlarını açıklar. Ayrı runtime rolü, S3 ve üç
süreç gereksinimleri güncel CelikPanel kurulumu için geçerli değildir.

## Doğrulanan hedef erişimi

- `https://bioindex.net` HTTPS yanıtı 200; Nginx yanıt verdi ve sertifika
  doğrulaması geçti. Bu yalnızca web sunucusu erişimidir, uygulama testi değildir.
- SFTP parola doğrulaması `bioindex_net@boston.celikhost.com:22` üzerinde,
  mevcut sabitlenmiş host key kullanılarak başarılı oldu. Hesap yalıtımlı;
  başlangıç dizini `/3`, site kökü `/3/public_html`. Bunlar SFTP jail içindeki
  sanal yollardır; hosting'in gerçek sistem dosya yolu teyit edilmedi. `/3` yolu
  systemd `WorkingDirectory` olarak kullanılmamalıdır.
- Panel ekran görüntüsü site SSH'sinin kapalı olduğunu ve `zip`/`unzip`
  bulunmadığını gösteriyordu; bunlar uzaktan ayrıca doğrulanmadı. Planlanan aktarım
  SFTP'dir; SSH komutu veya sunucuda paket açma gerektirmez.
- İlk keşifte PostgreSQL panelinde PostgreSQL 18 veritabanı `bioindex_net_kapsora`,
  kullanıcı `bioindex_net_kapsora_user` ve sıfır tablo görülmüştür. Kaydedilmemiş
  panel formu kimlik doğrulama kanıtı değildir. İlk `boston.celikhost.com:5432`
  bağlantı denemesi kimlik doğrulamaya ulaşmadan zaman aşımına uğradı. Sonraki
  kontrolde bağlantı başarılı oldu ve boş PostgreSQL 18.6 DB doğrulandı. Parola veya
  bağlantı sırrı bu belgeye yazılmaz.
- Tarayıcı otomasyonu kullanılamadı. Native uygulama çalışma zamanı, bağımlılıklar,
  proxy yönlendirmesi ve PostgreSQL bağlantısı doğrulanmış değildir.

## Tarihsel değişmez RC2 adayı

- Sürüm: `20261018-test-rc2`; kaynak makbuzu 1,818 dosya, kaynak izi
  `6190af20da103609e7a67f41980e806a0ac929460cafe1af00e46075e3200a9c`.
- Arşiv SHA-256: `5889749aa658c80caad6a2b3e4dc779d6907fce63e99be3fa8ea5cbc11be4f92`.
- Paket: 26 payload: 6 Linux ikilisi, 3 SPA, 10 deploy dosyası. Mevcut kaynak
  envanteri/parmak izi 1,818 dosya için kaydedildi.
- SFTP yüklemesi tamamlandı: `/3/kapsora-release-20261018-test-rc2` özel hedefinde
  manifest ve 26 payload dosyası, toplam 27 dosya / 126,180,223 bayt. Makbuz,
  her dosyanın boyut/hash readback doğrulamasını kaydediyor (`verifiedCount: 27`);
  public dizinin önceki listesi değişmedi. Hedef `/3` SFTP jail içindeki sanal
  yoldur, gerçek sistem yolu değildir. Bu yükleme dosyaların canlıya alındığı
  veya uygulamanın çalıştığı anlamına gelmez.
- Gizli değer içermeyen placeholder şablonu `runtime.env.example`,
  `/3/kapsora-runtime.env.example` yoluna yüklendi; 1,765 bayt ve SHA-256
  `89945d7e61dc4b08e5d6f3ad4d11450dd18c97a80716e49b66b75a2be727b4e5` değeri
  uzaktan readback ile doğrulandı. Bu yalnızca örnek yapılandırmadır; secret veya
  çalışan runtime yapılandırması değildir. Şablon temizliği makbuzu `COMPLETE`;
  yarım kalan aktarım kurtarma dosyası temizlendi. HTTPS denetimi sonrasında da
  200/Nginx yanıtı verdi; uygulama etkinleştirilmedi.
- Yerel kanıtlar: `tmp/bioindex-deployment/https-headers.txt`,
  `sftp-first-probe.json`, `database-first-probe.json`, `source-snapshot.json`
  `upload-receipt.json`, `template-cleanup-receipt.json` ve
  `partial-recovery.json`.

## Tarihsel RC2 dışarı açılacak yollar

Mevcut site yapılandırmasını koruyarak operatör şu yolları bağlar:

| URL | Uygulama içeriği |
|---|---|
| `https://bioindex.net/` | Admin SPA |
| `https://bioindex.net/portal/` | Provider SPA |
| `https://bioindex.net/uye/` | Member SPA |
| `https://bioindex.net/api/` | Operatörün yerel API sürecine proxy |

SPA sayfa yenilemeleri ilgili uygulamanın `index.html` dosyasına düşmelidir;
`/api/` SPA fallback'ine girmemelidir. API portu public açılmaz, API yanıtı
cache edilmez. Asistan site dosyalarını yükleyebilir ve özellik mevcutsa siteye
özel Programs panelini kullanabilir; panel yeteneği henüz doğrulanmadı. Proxy
yapılandırması ve global servis yönetimi bu site kapsamının dışındadır.

## Tarihsel RC2 çalıştırma önkoşulları (RC1 CelikPanel için geçerli değil)

- Operatör özel ve root olmayan çalışma kullanıcısı, kalıcı süreç yöneticisi,
  log yolu ve amd64 mimarisini doğrulamalıdır. Üç ayrı kalıcı süreç gerekir:
  `api`, `worker`, `scheduler`. Mevcut özel süreç paneli yeteneği henüz teyit
  edilmedi; web sitesi araçları bu süreçleri başlatmaz.
- `deploy/install.sh` ve systemd dosyaları global operatör referansıdır;
  site hesabıyla çalıştırılmaz. Asistan root/sudo yetkisi kullanmaz. Siteye özel
  Programs paneli destekleniyorsa uygulama süreçleri oradan yönetilebilir.
- PostgreSQL 18 gereklidir. Migration yetkisini DB sahibi verir; doğrulanmış
  bağlantıda bu uygulamayla sınırlı, DB sahibi onaylı migration yetkili hesapla
  yürütülebilir. Runtime rolü ayrı tutulur. Kod SQL rolü olarak `kapsora_app`
  değerini sabit kullanır; bağlantı URL'sindeki kullanıcı adı değiştirilebilir.
  Operatörden rol/yetki planı beklenir; genel `GRANT ALL` yetkisi verilmez.
- Hazır olma durumu, tarayıcıdan HTTPS ile erişilen özel S3 uyumlu servis ve iki
  özel bucket ile erişilebilir `clamd` tarayıcısı gerektirir. SMTP isteğe bağlıdır;
  davetler staging/production benzeri yapılandırmada kapalı kalır.
- Gizli değerler yalnızca operatörün korumalı ortam yapılandırmasında ve web kökü
  dışında tutulur; repoya, belgeye veya public dizine konmaz.

## Tarihsel RC2 kabul kontrolleri

1. Tam SFTP aktarım makbuzunu (`upload-receipt.json`) alın ve inceleyin.
2. Beklenen DB host/port bilgisini ve ayrı sahip/runtime rol planını alın.
3. Operatör amd64 mimarisini, süreç yönetimini, proxy'yi, özel bucket'ları ve
   clamd'yi doğrulasın.
4. DB host/port, bağlantı, rol sınırları ve DB sahibi yetkisi doğrulandıktan sonra
   yalnızca bu uygulamaya daraltılmış DB-owner onaylı migration yürütülebilir.
   Global `install.sh` çalıştırmayın; staging/production seed korumasını
   atlatmayın ve başlangıç verisini ayrıca planlayın.
5. `/`, `/portal/`, `/uye/`, `/api/` yollarını HTTPS üzerinden ve uygulama
   readiness durumunu doğrulayın; şu anda bilinen tek web sonucu Nginx HTTPS 200'dür.

Makbuzlar `tmp/bioindex-deployment/` altındadır; parolalar, anahtarlar,
kimlik bilgileri veya bağlantı dizeleri buraya kopyalanmaz. Yüklenen
`runtime.env.example` yalnızca gizli değer içermeyen placeholder şablonudur;
gerçek runtime yapılandırması yüklenmedi ve uygulama etkinleştirilmedi.
