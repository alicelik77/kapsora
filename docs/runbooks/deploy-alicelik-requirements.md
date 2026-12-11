# alicelik.com.tr için dağıtım önkoşulları

**Tarih:** 2026-11-03  
**Amaç:** Sunucu operatörünün kurulumu planlaması ve aşağıdaki önkoşulları doğrulaması.

## Sorumluluk sınırı

Asistanın erişimi `alicelik.com.tr` aboneliğinin izinli dosyaları ve bu projeye ayrılmış PostgreSQL veritabanıyla sınırlıdır; root veya sudo erişimi verilmez. Bağımlılıkların kurulumu, servislerin ve proxy'nin yönetimi, veritabanı rolü ve şema migrasyonları operatörün sorumluluğundadır. Uygulama servisleri ayrıca yalnız bu projeye ayrılmış dosya deposuna, zararlı yazılım tarama servisine ve varsa SMTP servisine erişir. Bu belge kurulumun yapıldığını veya sunucudaki durumun doğrulandığını söylemez.

## Operatör kontrol listesi

| Alan | Operatörün kontrol edeceği / hazırlayacağı | Durum |
|---|---|---|
| Linux ve paket | Sunucu mimarisini doğrulayın. Dağıtım için mevcut uygulama paketi `RC2 linux/amd64`'tür. Paket doğrulaması için operatör tarafında Python 3 ve `tar` gerekir. | Sunucu mimarisi henüz doğrulanmadı |
| Go servisleri | Paketteki `api`, `worker`, `scheduler` süreçlerinin her birini ayrı, kalıcı servis olarak çalıştırın. Root olmayan özel bir kullanıcı kullanın; yeniden başlatma sonrası otomatik başlatma, hata sonrası yeniden başlatma ve uygulama kapsamıyla sınırlı log erişimi sağlayın. | Operatör kurar |
| Uygulama ağı | API'yi operatörün onayladığı boş yerel portta, örneğin `127.0.0.1:8080`, dinletin. 8080'in uygunluğunu önceden teyit edin. Servis portunu genel ağa açmayın. | Port teyidi gerekli |
| Web kökleri ve dosyalar | Üç SPA için `/`, `/portal/` ve `/uye/` yollarını hazırlayın; derlenmiş uygulama dosyalarını asistan bu siteye yükler. İkilileri, sürüm arşivlerini ve gizli yapılandırmayı web document root dışında tutun. Kullanıcı belgeleri özel nesne deposunda kalır; karantina ve temiz dosya alanları herkese açık olmasın. Alt sayfalarda sayfa yenileme uygun SPA'nın `index.html` dosyasına dönmeli; `/api/` bu geri dönüşe girmemeli. | Operatör yolları hazırlar; asistan dosyaları yükler |
| Mevcut web sunucusu | Mevcut CelikPanel SSL ve Nginx yapılandırması operatör yönetimindedir. Var olan sunucu yapılandırmasını koruyarak yalnızca gerekli proxy yönlendirmelerini ekleyin; `install.sh` çalıştırmayın ve tümüyle boş bir Nginx server yapılandırmasını kopyalamayın. | Mevcut kurulum durumu doğrulanmadı |
| Reverse proxy | `/api/` isteklerini yerel API portuna yönlendirin; dışarıya API portunu açmayın. Host bilgisini koruyun, istemciden gelen sahte proxy başlıklarını temizleyip yalnızca güvenilir proxy bilgisini iletin. API yanıtları için cache'i kapatın. Genel erişimli health uçlarını yayımlamayın. | Operatör yapılandırır |
| PostgreSQL | PostgreSQL 18 zorunludur (`uuidv7()` kullanımı). `btree_gist`, `citext` ve `pg_trgm` uzantıları kurulup kullanılabilir olmalıdır. Uygulama için ayrılmış veritabanı kullanın. | Sürüm ve uzantılar teyit edilmeli |
| Migrasyonlar ve rol | Operatör, rolü/rolleri önceden oluşturur ve migrasyonları DDL sahibi yetkisiyle çalıştırır; migrasyonların verdiği uygulama nesnesi izinlerini korur. Runtime rolü kodda `kapsora_app` olarak sabittir; süper kullanıcı olmamalı, `BYPASSRLS` taşımamalı ve tabloların sahibi olmamalıdır. FORCE RLS, tablo sahibine evrensel atlatma sağlamaz; bu nedenle runtime role `BYPASSRLS` vermeyin. Bu uygulamanın DB'si ve rolleri ayrılmış olmalı. Mevcut `kapsora_app` başka bir uygulama/DB düzeni için kullanılıyorsa rol adı çakışmasını raporlayın; kod uyarlaması olmadan yeniden kullanmayın. Asistanın `CREATEROLE` veya genel DB süper kullanıcı yetkisi yoktur; bunları sağlamaya çalışmayın. | Operatör hazırlar |
| Nesne deposu | S3 uyumlu depoda iki özel bucket oluşturun: karantina/yükleme ve taramadan geçmiş dosyalar için. Herkese açık bucket veya anonim erişim açmayın. API ve worker için kısıtlı anahtara her iki bucket üzerinde kimlik doğrulamalı `HeadBucket` ile nesne `Get`, `Put`, `Delete` izinlerini verin (kopyalama kaynak nesneyi okur, hedefe yazar). Bucket oluşturma/yönetici izni runtime anahtarına verilmemeli. | Operatör hazırlar |
| S3 adresi ve imzalı URL | Uygulama aynı S3 endpoint'ini tarayıcıya verilecek imzalı yükleme/indirme URL'lerinde de kullanır; bu nedenle endpoint tarayıcıdan HTTPS ile erişilebilir olmalıdır. Path-style adresleme ve SigV4 desteklenmeli. SPA ile farklı origin kullanılırsa CORS'ta `https://alicelik.com.tr` kaynağına izin verin. Bucket'ları yine özel tutun. | Sağlayıcıyla teyit edilmeli |
| Erişim anahtarı | Konfigürasyondaki `KAPSORA_MINIO_ROOT_USER` ve `KAPSORA_MINIO_ROOT_PASSWORD` adları yanıltıcıdır: uygulama bunları S3 erişim anahtarı olarak okur. Root/ yönetici anahtarı yerine kısıtlı uygulama anahtarı girin. | Operatör güvenli anahtar üretir |
| Zararlı yazılım taraması | Özel ağda `clamd` çalıştırın; TCP `3310` (veya operatörün belirlediği adres) uygulama süreçlerinden erişilebilir, imzalar güncel olsun. API readiness kontrolü PostgreSQL, her iki bucket ve `clamd` erişimini denetler; bunlardan biri hazır değilse readiness başarısız olur. Worker dosyaları bu tarayıcıyla tarar. | Operatör kurar |
| E-posta | SMTP ilk servis açılışı için zorunlu değildir. Bildirim e-postası göndermek için TLS destekli SMTP relay gerekir. Davet e-postası teslimatı mevcut yapılandırmada staging/production için kapalıdır; SMTP tanımlamak tek başına davet gönderimini açmaz. | İhtiyaca göre operatör sağlar |
| Gizli yapılandırma | Gizli değerleri web kökü dışındaki, yalnızca servis kullanıcısının okuyabildiği operatör kontrollü secret dosyasında sağlayın; repoya, sohbete veya kod içine koymayın. `KAPSORA_ENV=staging`, `KAPSORA_COOKIE_SECURE=true`, `KAPSORA_PUBLIC_BASE_URL=https://alicelik.com.tr`, `KAPSORA_INVITATION_LINK_BASE=https://alicelik.com.tr` ayarlayın. `KAPSORA_INVITATION_DELIVERY_MODE=disabled` bırakın. | Operatör ayarlar |
| Anahtarlar ve bağlantı | Uygulama rolünün `KAPSORA_DATABASE_URL` bağlantısını ve S3 erişim anahtarı/parolasını sağlayın. `KAPSORA_COOKIE_SIGNING_KEY` ve hassas alan şifrelemesinin `KAPSORA_LOCAL_MASTER_KEY` anahtarları birbirinden bağımsız, her biri tam 32 rastgele baytın 64 karakterlik hex gösterimi olmalı. Anahtarları koruyun; şifreleme anahtarı veriyle birlikte yedeklenmezse şifreli alanlar geri açılamaz. | Operatör üretir ve korur |

## Hazır olduğunu bildirmek için gerekenler

Operatör şu bilgileri teyit ederek dağıtım planına eklesin: Linux dağıtımı ve mimari; uygulama dosyalarının yerleşim yolu; üç servisin kullanıcı/servis yönetimi ve log yolu; API için ayrılan yerel port; SPA köklerinin ve `/api/` proxy hedefinin yolu; PostgreSQL endpoint'i/sürümü, ayrılmış DB adı ve migrasyon sahibi tarafından sağlanan rol/yetki planı; S3 sağlayıcı/endpoint, bucket adları ve browser HTTPS erişimi; `clamd` adresi; kullanılacaksa SMTP relay gereksinimi.

Migrasyon sahibi bağlantısı operatörde kalır. Operatör, servisleri kontrollü durdurarak `migrate up` aracını çalıştırır; araç sahibi bağlantısını `KAPSORA_DATABASE_URL` üzerinden okur (`KAPSORA_MIGRATE_DATABASE_URL` değişkenini doğrudan okumaz). Sonrasında şema sürümü/dirty durumu ve uygulama rolüyle bağlantı doğrulanır. Asistana migrasyon sahibinin veya sunucu yöneticisinin parolası verilmez. Örnek veriler için mevcut seed aracının staging/production koruması atlatılmaz; dış müşteri testinin başlangıç verileri ayrıca hazırlanır.

## Bilinenler ve henüz doğrulanmayanlar

- Önceki alan adı bağlantı kontrolünde `alicelik.com.tr` bağlantısı başarılı olmuş; CelikPanel Nginx üzerinden alan adının TLS erişimi çalışıyor olarak raporlanmıştır.
- Sunucunun mimarisi, boş portları, PostgreSQL sürümü/uzantıları, nesne deposu, tarayıcıdan S3 erişimi, `clamd`, SMTP ve servis yönetimi bu çalışma kapsamında kontrol edilmedi. API readiness kontrolü PostgreSQL'i, iki bucket'ı ve `clamd` ping'ini denetler; başka export hedefleri mevcut çekirdek readiness şartı değildir.
- Prebuilt Go paketini çalıştırmak için sunucuda Go, Node.js/pnpm, Java veya Docker kurulması beklenmez. Go kaynak kodundan derleme/development ortamı bu dağıtım önkoşulunun parçası değildir.
- Python 3 ve `tar` yalnızca operatörün dağıtım paketini doğrulama işlemi içindir.
- Bu kontrol listesi global firewall değişikliği, işletim sistemi yükseltmesi veya yerel/zayıf parola, seed ya da koruma atlatma kurulumu tarif etmez.
