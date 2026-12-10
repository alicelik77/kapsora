# Kapsora — bioindex.net sunucu kurulum talimatı

**Sunucu yöneticisi için kurulum ve durum kaydı · 10 Kasım 2026**

## Güncel durum — continuation-rc1 etkin, salt-okunur kabul geçti

`20261110-continuation-rc1`, 10.11.2026 04:45:16 UTC'de (`07:45:16` Türkiye) `bioindex.net → app/bin/server` konumuna yüklendi; izin `755`, boyut `41.246.880` bayt ve SHA-256 tam geri okumayla doğrulandı. Önceki ikili geri dönüş için korundu. İlk 04:45:29 UTC kontrolünde RC3 etkin ve `restartRequired: true` idi. Yeniden başlatma sonrası **07:10:21 UTC** kontrolü RC1'i etkin gösterdi; sağlık/readiness `ok`/`ready`, üç uygulama varlık hash'i eşleşiyor, `restartRequired: false`.

RC1 için gerçek sunucu salt-okunur kabulü **5 rol ve 58 masaüstü/telefon görünümünde geçti**. Kapsam dört ek finansal görünümle tenant kapsamlı mutabakat geçmişi ve dışa aktarma listesini içerdi; engellenen istek, beklenmeyen tarayıcı hatası veya başarısız GET yoktu. Bu yalnızca okuma/erişim kabulüdür; dışa aktarma indirmesi, karar, ödeme, yazma, belge uçtan uca veya kurumsal UAT kabulü değildir. [RC1 hosted kabul makbuzu](tmp/bioindex-deployment/continuation-activated-acceptance.json), [koşu günlüğü](tmp/bioindex-deployment/continuation-activated-readonly.log), [etkin sürüm kontrolü](tmp/bioindex-deployment/continuation-staging-live-check.json), [birleşik kapanış makbuzu](tmp/bioindex-deployment/continuation-closeout.json). Etkinleştirme yalnızca program dosyasını değiştirdi; veritabanı, ortam değişkenleri ve genel web dizini değiştirilmedi.

### Tarihsel durum — 10.11.2026 00:23 UTC canlı kontrolü

> Aşağıdaki sürüm ve dosya bilgileri önceki RC2 canlı kontrolünü kaydeder. Bu bölüm güncel etkin sürüm bildirimi değildir; RC3 daha sonra yüklenip etkinleştirildi.

## Amaç ve kurulum profili

Kapsora, `https://bioindex.net/` adresinden kullanılacak. Bu adres uygulamanın giriş ekranıdır. `/health` kullanıcıların gireceği adres değildir; panelin programın çalıştığını kontrol ettiği yoldur.

Program CelikPanel'de yapılandırılmıştır. Aşağıdaki tablo ve 00:23 canlı kontrolü önceki RC2 durumunu belgeler. Kurulum adımları bioindex.net CelikPanel profili için başvuru kaydıdır; program kaydını yeniden oluşturmayın, yayınlamayın veya anahtar/veritabanı ayarlarını değiştirmeyin. Kullanıcı ve kurum kabulü bu kontrolün kapsamı dışındadır.

| Bilgi | Değer |
|---|---|
| Sunucu | `boston.celikhost.com` |
| Site | `bioindex.net` |
| Hedef sistem | Linux x86_64 / amd64, Ubuntu 24.04 |
| Yüklenen paket | `20261109-demo-usability-rc2` |
| Site içindeki program | `app/bin/server` |
| Dosya izni | `755` — yüklemede doğrulandı |
| Dosya boyutu | `41218208` bayt |
| SHA-256 | `b00bb8942204d59749d51d1551e2db6147a760e2023171f5bc58df0559f1ce12` |
| Son doğrulanan durum | 10.11.2026 00:23:56 UTC: etkin sürüm `20261109-demo-usability-rc2`; health `ok`, readiness `ready`, üç SPA varlık hash'i eşleşti, yeniden başlatma gerekmiyor. Kanıt: `tmp/bioindex-deployment/demo-usability-staging-live-check.json`. |

SFTP hesabında görülen `/3/app/bin/server` yolu, hesabın yalıtılmış dosya görünümündeki sanal yoldur. Sunucunun gerçek kök dosya yolu veya `HOME` değeri olarak kullanılmamalıdır.

## 1. Çalışma modelini koruyun

- Alan adı için **tek program** çalışacak. API, arka plan işçisi ve zamanlayıcı bu programın içindedir.
- Program statik derlenmiştir. Sunucuya Go, Python, Node.js, PHP, uygulama için ayrı cron veya ayrı worker/scheduler servisi kurulmayacak.
- Bu kurulumda S3/MinIO gerekmez. Belgeler uygulamanın özel veri klasöründe saklanır.
- Uygulama siteye ait kısıtlı hesapla çalışmalı; root olarak çalıştırılmamalıdır.
- Programın komut çalıştırma veya sistem genelinde yazma yetkisine ihtiyacı yoktur. Mevcut sandbox korunmalıdır.
- Program limiti: **512 MiB bellek, 1 CPU, 256 süreç/iş parçacığı**. ClamAV, sunucunun yönettiği ayrı hizmettir.
- SMTP ve e-posta davet gönderimi bu profilde kapalıdır; SMTP portları açılmayacak.

## 2. PostgreSQL bağlantısını doğrulayın

| Ayar | Değer |
|---|---|
| Sürüm | PostgreSQL 18 |
| Uygulama içinden adres | `127.0.0.1` |
| Port | `5432` |
| Veritabanı | `bioindex_net_kapsora` |
| Kullanıcı | `bioindex_net_kapsora_user` |
| Yerel bağlantı SSL kipi | `disable` |

Mevcut kullanıcı hem şema geçişlerini (migration) hem uygulamayı çalıştıracak. Kullanıcı bu veritabanının sahibi olarak kalmalı; `kapsora_app` veya başka bir runtime rolü oluşturulmayacak. Ek yönetici SQL betiği çalıştırılmayacak.

Bu hesaba superuser, BYPASSRLS, rol oluşturma, veritabanı oluşturma veya replication yetkisi verilmemelidir. Program bu yetkileri taşıyan veya bu tür bir role üyeliği bulunan hesabı reddeder.

PostgreSQL kurulumunda `btree_gist`, `citext` ve `pg_trgm` eklenti dosyaları erişilebilir olmalıdır. Eklentileri ve tabloları uygulamanın başlangıç migration'ları oluşturur. PostgreSQL 18'in `uuidv7()` işlevi kullanıldığı için eski sürüm yeterli değildir.

Bağlantının **uygulamanın gerçek çalışma ortamından**, yukarıdaki kullanıcıyla yapılabildiğini doğrulayın. Yalnız sunucu yöneticisi hesabından başarılı bağlantı yeterli değildir. Yerel uygulama bağlantısı için PostgreSQL'i internete açmak gerekmez.

Migration'lar açılışta otomatik, kilitli ve transaction içinde uygulanır. Ayrı `migrate` argümanı girilmez. Migration hatasında logdaki nedeni giderin; sürüm tablosunu elle değiştirerek veya “dirty” durumunu silerek hatayı geçiştirmeyin. Uygulamanın ortak bağlantı havuzu en fazla 6 bağlantıdır.

## 3. ClamAV Unix soketini doğrulayın

- `clamd` çalışıyor ve imza veritabanı güncel olmalı.
- Soket yolu: **`/run/clamav/clamd.ctl`**.
- Bu soket, yalnız sunucu üzerinde değil, **CelikPanel programının sandbox ortamında da görünür ve bağlanılabilir** olmalı.
- Program hesabının sokete bağlanma ve üst dizinlerden geçiş izinleri olmalı. Gerekli grup/ACL ve sandbox görünürlüğünü panelin desteklediği yöntemle sağlayın; genel yazma izni veya sandbox'ın kaldırılması gerekmez.
- Program dosyayı `INSTREAM` protokolüyle gönderir. ClamAV'ın uygulamanın belge klasörünü doğrudan okumasına gerek yoktur.
- `StreamMaxLength` en az **25 MiB** olmalı. Programın tarama üst sınırı 25 MiB'dir.
- **TCP 3310 açılmayacak; TCP bağlantısı kullanılmıyor.**

ClamAV geçici olarak erişilemezse program çalışmaya devam eder; belgeler karantinada tarama bekler ve indirilemez. Bu nedenle `/health` yanıtının başarılı olması ClamAV'ın erişilebilir olduğunu tek başına kanıtlamaz.

## 4. Kalıcı veri alanını hazırlayın

Panelin program için verdiği `HOME`, kalıcı **`app/data`** dizinini göstermeli ve program hesabı tarafından yazılabilir olmalıdır. Geçici bir dizin kullanılmamalı; yeniden başlatmada veya program güncellemesinde veri silinmemelidir.

Program şu dizinleri kendisi oluşturur:

```text
$HOME/storage/quarantine/
$HOME/storage/secure/
```

İki dizin aynı dosya sisteminde bulunmalıdır; temiz dosyalar aralarında atomik yeniden adlandırmayla taşınır. Dizin izinleri `0700` olur. Bu dizinleri `public_html` altına taşımayın, statik URL ile yayımlamayın ve sembolik bağ kullanmayın. Dosyalar yalnız yetkili uygulama istekleri üzerinden sunulur.

Uygulamanın belge depolama bütçesi başlangıçta **1024 MiB** olarak ayarlanacak. Hesabın site, e-posta ve veritabanlarıyla paylaşılan toplam **10 GB** kotası ayrıca izlenmelidir. Uygulama bütçesi, hesap genelindeki boş alanın ölçümü değildir.

## 5. Ortam değişkenlerini girin

Değerleri **Programlar → ilgili program → Ortam değişkenleri** ekranına girin. Aşağıdaki blok gerçek parola veya anahtar içermez. Üç yer tutucuyu gerçek değerlerle değiştirin; `<...>` ifadelerini olduğu gibi kaydetmeyin.

```dotenv
DATABASE_URL=postgres://bioindex_net_kapsora_user:<URL_KODLANMIS_DB_PAROLASI>@127.0.0.1:5432/bioindex_net_kapsora?sslmode=disable
KAPSORA_ENV=production
KAPSORA_FIELD_ENCRYPTION_ENABLED=true
KAPSORA_LOCAL_MASTER_KEY=<BIRINCI_64_HEX_KARAKTER>
KAPSORA_COOKIE_SIGNING_KEY=<IKINCI_64_HEX_KARAKTER>
KAPSORA_COOKIE_SECURE=true
KAPSORA_PUBLIC_BASE_URL=https://bioindex.net
KAPSORA_INVITATION_LINK_BASE=https://bioindex.net
KAPSORA_INVITATION_DELIVERY_MODE=disabled
STORAGE_BACKEND=local
MAX_UPLOAD_MB=50
STORAGE_BUDGET_MB=1024
CLAMD_SOCKET=/run/clamav/clamd.ctl
```

**Veritabanı alanlarının şifrelenmesini seçin.** Varsayılan seçenek açıktır: `KAPSORA_FIELD_ENCRYPTION_ENABLED=true` bırakın ve `KAPSORA_LOCAL_MASTER_KEY` için 64 hex karakterli rastgele bir anahtar girin. İlk kurulumda şifrelemeyi kapatmak için `false` ayarlayın ve `KAPSORA_LOCAL_MASTER_KEY` satırını tamamen kaldırın. Kapalı seçenekte ilgili alanların değerleri okunabilir biçimde saklanır; arama ve mükerrer kayıt kontrolleri anahtarsız çalışır.

Kip ve anahtar, veritabanının **ilk başarılı başlatmasından önce** seçilmelidir. Veritabanı henüz boş olsa bile ilk başlatma tercihi sabitler. Sonradan ON/OFF değişikliği mevcut veriyi dönüştürmez; kip uyuşmazlığında program başlamayı reddeder. Alan şifrelemesi açıkken yanlış master key de başlamayı engeller. Dolu veritabanları için ON/OFF dönüşümü yoktur. Bu ayar tenant başına değil, kurulum genelindedir. Her iki kipte de `KAPSORA_COOKIE_SIGNING_KEY` zorunludur. Parolalar Argon2id ile hashlenir; HTTPS, kimlik doğrulama ve oturum korumaları, özel dosya erişimi ve ClamAV akışı aynen sürer. Disk şifrelemesi ayrı bir katmandır.

Bu sürüm açık ve kapalı şifreleme seçimini destekler. Önceki yalnızca şifreli çalışan programı, şifreleme kapalı başlatılmış veritabanıyla kullanmayın. Geri dönüş sürümü de seçilen modu desteklemelidir.

Veritabanı parolasındaki URL özel karakterlerini URL kodlamasıyla yazın. Önceden `KAPSORA_DATABASE_URL` tanımlandıysa kaldırın veya `DATABASE_URL` ile birebir aynı yapın; çelişen iki değer programın açılmasını engeller.

Şifreleme açıkken `KAPSORA_LOCAL_MASTER_KEY` ve `KAPSORA_COOKIE_SIGNING_KEY` birbirinden bağımsız rastgele 32 baytlık değerler olmalı; her biri 64 hex karakterden oluşmalıdır. Mevcut kurulum varsa anahtarları koruyun. Yeni kurulumda aşağıdaki komutu iki ayrı kez çalıştırıp anahtarları üretebilirsiniz. Şifreleme kapalıyken yalnızca cookie imzalama anahtarı gerekir; komutu bir kez çalıştırın ve master key satırını eklemeyin:

```sh
openssl rand -hex 32
```

Bu komut uygulama programı tarafından çalıştırılmaz ve sunucuya ek uygulama çalışma zamanı kurmayı gerektirmez. Anahtarları yalnız paneldeki ilgili alanlara girin ve korumalı yedekte saklayın. Bu belgeye veya dönüş raporuna yazmayın. Ana şifreleme anahtarının kaybı/değişimi mevcut şifreli verileri okunamaz yapabilir; güncellemelerde yeniden anahtar üretmeyin.

### Anahtarlar sonradan değiştirilecekse

- Şifreleme seçimini ve açık modun veri anahtarını veritabanının ilk başarılı başlatmasından önce belirleyin. Veritabanında henüz iş kaydı olmasa da bu seçimler ilk başlatmada sabitlenir. Bu kural cookie imzalama anahtarının kontrollü değişimini engellemez.
- `KAPSORA_LOCAL_MASTER_KEY` şifreli veritabanı alanlarını ve anahtara bağlı arama eşleştirmelerini etkiler. İlk başlatmadan sonra panelden doğrudan değiştirilmemelidir. Önce eski anahtar ve yedekler korunmalı; uygulama ekibi eski anahtarla çözme, yeni anahtarla yeniden şifreleme ve ilgili arama indekslerini yenileme geçişini hazırlamalıdır. Mevcut yerel anahtar sağlayıcısı bu geçişi otomatik yapmaz.
- `KAPSORA_COOKIE_SIGNING_KEY` kontrollü biçimde değiştirilebilir; şifreli veritabanı alanlarının çözülmesini etkilemez. Mevcut kodda oturum isteklerinin CSRF belirteçleri ve liste sayfalama belirteçleri bu anahtara bağlıdır. Değişimden sonra açık ekranlarda eski belirteçler reddedilebilir; oturum bilgisi ve listeler yenilenmelidir. Bu anahtarın değiştirilmesi veritabanındaki oturumları kendiliğinden iptal etmez; tüm oturumların kapatılması isteniyorsa ayrıca iptal işlemi gerekir.

Şu değerleri panel kendisi sağlamalıdır:

| Değişken | Beklenen |
|---|---|
| `HOST` | `127.0.0.1` |
| `PORT` | Panelin bu programa ayırdığı port |
| `HOME` | Uygulamaya ait kalıcı `app/data` dizininin sandbox içindeki mutlak yolu |

Rastgele bir port veya `/3` gibi SFTP sanal yolunu bu alanlara yazmayın. Uygulama portu dışarıya açılmayacak.

`MAX_UPLOAD_MB=50` yapılandırılmış yükleme tavanıdır; ClamAV sınırı nedeniyle mevcut sürüm **25 MiB üzerindeki kullanıcı dosyalarını reddeder**. Bu ayar 50 MiB dosyanın taranabileceği anlamına gelmez.

## Demo hesapları ve örnek veriler — ilk kurulum referansı

Bu alan adı sentetik verili dış test hedefi olarak seçilmiştir. Demo hesapları ve örnek verilerin hazırlanması, dosya yüklemesinden ayrı bir adımdır; bu belgede kullanıcı/kurum verisi hazırlığı veya canlı veri değişikliği yapılmaz. Mevcut hesapların ve test senaryolarının durumu uygulama ekibi tarafından ayrıca doğrulanmalıdır.

## 6. İlk kurulum referansı: programı panelde tanımlayıp başlatma

Bu kurulum bioindex.net'de tamamlanmıştır; yalnızca eksik kalan altyapı kontrolü için operatör runbook'u olarak kullanın. Mevcut çalışan program kaydına müdahale etmeyin.

1. **bioindex.net → Programlar** sekmesini açın.
2. Aynı uygulama için daha önce program kaydı oluşturulmuşsa onu kullanın; ikinci bir kayıt oluşturmayın. Kayıt yoksa **Kendi derlediğim bir program** seçin.
3. Alanları şöyle doldurun:

   | Panel alanı | Değer |
   |---|---|
   | app/bin içindeki program dosyası | `server` |
   | Argümanlar | **Boş bırakın** |
   | Sağlık yolu | `/health` |

4. Yeni kayıt için **Oluştur** düğmesine basın.
5. Önceki bölümdeki ortam değişkenlerini kaydedin.
6. **Yayına al** düğmesine basın.
7. Panelin programı sunucu yeniden açıldığında başlattığını ve beklenmeyen çıkışta yeniden başlatma davranışını doğrulayın. Sürekli hata ile yeniden başlama varsa önce logdaki nedeni giderin.
8. Normal durdurma/güncellemede SIGTERM gönderilmeli ve yaklaşık 10 saniyelik düzenli kapanış süresi tanınmalıdır. Loglar panelin standart çıktı/hata ekranından izlenir.

`server` zaten yüklenmiştir; yukarıdaki SHA-256 ile eşleşiyorsa tekrar yüklemeyin. Dosya doğrulanacaksa site dizinindeyken `sha256sum app/bin/server` kullanılabilir.

## 7. HTTPS ve site yönlendirmesini doğrulayın

Panelin nginx'i HTTPS'i sonlandırmalı ve **bioindex.net alan adının bütün uygulama yollarını** programın `127.0.0.1:PORT` adresine HTTP üzerinden iletmelidir. Yalnız `/health` veya `/api` için yönlendirme yeterli değildir. Eski statik karşılama sayfası uygulamanın önünde kalmamalıdır.

| Adres/yol | Görev |
|---|---|
| `https://bioindex.net/` | Yönetim/giriş arayüzü; kullanıcıya verilecek ana adres |
| `/portal/` | Sağlayıcı arayüzü |
| `/uye/` | Üye arayüzü |
| `/api/` | Uygulama API'si |
| `/health` | Panelin süreç sağlık kontrolü |
| `/health/ready` | Veritabanı, dosya deposu ve ClamAV hazır olma kontrolü |

Bu yollar aynı program tarafından sunulur. Ayrı SPA dosyası yayımlamaya veya ayrıca API/worker servisi açmaya gerek yoktur.

Siteye ait proxy ayarlarında:

- `Host` bilgisi korunmalı.
- Yerel proxy `X-Forwarded-Proto: https` göndermeli.
- `X-Forwarded-For`, gerçek istemciyi gösteren **tek IP adresi** olarak proxy tarafından yazılmalı. İstemciden gelen başlığı aynen geçirmek veya virgüllü zinciri aktarmak bu programın beklentisine uymaz.
- API ve belge yanıtları ortak proxy önbelleğine alınmamalı.
- İstek gövdesi limiti uygulamanın kabul ettiği dosyayı engellememeli. Bu site için nginx karşılığı **`client_max_body_size 50m`** uygundur; uygulamanın 25 MiB tarama sınırını değiştirmez.
- `app/bin`, `app/config` ve `app/data` içerikleri web üzerinden statik olarak sunulmamalı.

Bu ayarları panelin site/program yapılandırmasıyla yapın; panelin ürettiği global dosyaları elle değiştirerek diğer siteleri etkilemeyin.

## 8. Güncel durum ve kalan kabul kontrolleri

10.11.2026 00:23:56 UTC canlı kontrolü çalışma sürümünü, üç uygulama varlık hash'ini, health `ok` ve readiness `ready` durumunu doğrulamıştır. 00:30–00:32 UTC temel erişim kontrolünde 10 demo hesabının tamamı giriş, `/me`, kurum değiştirme, korumalı okuma ve çıkışı geçti; ilk koşudaki iki HTTP 429 yanıtı yaklaşık iki dakika sonra ayrı tekrarlarla çözüldü. Parola değişimi zorlanmadı, iş kaydı yazılmadı. Bu kanıtlar tam iş akışı, belge/EICAR veya müşteri kabulü değildir. Makbuzlar: `tmp/bioindex-deployment/demo-usability-staging-live-check.json` ve `tmp/bioindex-deployment/overnight-20261110-live-login-composed.json`.

### Sunucu yöneticisinin tamamlayacağı kontroller

- [x] Program panelde çalışıyor; etkin sürüm ve health/readiness canlı olarak doğrulandı. Sürekli yeniden başlama durumu ayrıca logla incelenmedi.
- [ ] Logda `panel initialized` görülüyor; migration veya veritabanı hatası yok.
- [ ] `https://bioindex.net/` eski barındırma sayfası yerine Kapsora giriş ekranını açıyor.
- [x] Üç uygulama (`/`, `/portal/`, `/uye/`) için etkin sürüm varlık hash'leri eşleşiyor.
- [x] Canlı sağlık yanıtı `ok`, readiness yanıtı `ready` olarak doğrulandı. Bu, gizli yönetim/log ayrıntılarını veya her kullanıcı iş akışını doğrulamaz.
- [ ] Uygulamanın kısıtlı ortamından PostgreSQL ve ClamAV Unix soketine erişim doğrulandı.
- [ ] Özel depolama dizinleri kalıcı, doğru izinli ve web üzerinden erişilemez.
- [ ] Panelden **Yeniden başlat** sonrasında aynı kontroller tekrar geçiyor; ortam değişkenleri ve veriler korunuyor.

### Uygulama ekibiyle kalan kabul kontrolleri

Demo kullanıcıları mevcuttur: 10 hesaptaki temel oturum/korumalı okuma ve çıkış ayrı koşularla doğrulanmıştır. Bu, her iş akışının veya her örnek senaryonun hazır olduğunun kabulü değildir. Sınırlı demo için onaylı rol hesabı seçimi ve test sorumlusunun sözlü ilettiği ortak demo parolası kullanılabilir; parolayı bu belgeye yazmayın. Kullanıcı, kurum veya örnek kayıtları rastgele SQL ile eklemeyin; gerekiyorsa uygulama ekibinin onaylı hazırlık yolunu kullanın.

Genişletilmiş rol ve belge kabulinde:

- `GET /api/v1/admin/dependencies` üzerinden durumlar kontrol edilir. Geçerli yönetici oturumu, kurum UUID'sini taşıyan `X-Tenant-ID`, `X-Kapsora-App: backoffice` başlığı ve `identity.user.manage` yetkisi gerekir. Oturumsuz isteğin reddedilmesi bağımlılık arızası değildir.
- Yetkili yükleme akışında küçük, temiz bir dosya yüklenir. Tarama sonrasında güvenli depoya geçmeli ve yalnız yetkili kullanıcı tarafından indirilebilmelidir.
- Standart **EICAR test dosyası**, yalnız test için aynı akışta yüklenir. Enfekte olarak kaydedilmeli, dosya silinmeli ve indirilememelidir. Tarayıcı veya yerel antivirüs dosyayı göndermeden engellerse bu sonuç sunucunun ClamAV testinin geçtiği anlamına gelmez.
- Taranamayan dosyanın karantinada kalması ve daha sonra yeniden denenmesi uygulama ekibiyle doğrulanır. Bu deneme için paylaşılan ClamAV hizmetini plansız durdurmayın.

## 9. Yedekleme ve sonraki güncellemeler

PostgreSQL verisi, `$HOME/storage` içeriği, panel ortam yapılandırması ve iki güvenlik anahtarı birlikte geri yüklenebilecek şekilde yedeklenmelidir. Yalnız program dosyasının yedeği uygulama verisini kurtarmaz. Yedekler web kökünde tutulmamalı ve geri yükleme yöntemi kaydedilmelidir.

Sonraki güncellemelerde yeni, doğrulanmış `server` dosyası `app/bin/server` yerine alınır; izin `755` ve beklenen SHA-256 kontrol edilir, ardından **Programlar → Yeniden başlat** kullanılır. Çalışan ikiliyi yarım dosya bırakacak şekilde doğrudan kesip yazmak yerine, aktarımı geçici dosyada tamamlayıp doğruladıktan sonra atomik değiştirme veya panelin güvenli güncelleme yöntemi kullanılmalıdır. `app/data`, veritabanı ve anahtarlar korunur; ilk kurulum ayarları tekrar yapılmaz.

Önceki ikili `app/bin/server.rollback-20261108-panel-rc1` adıyla saklanmıştır. **O eski sürüm farklı depolama/rol varsayımları taşır; doğrudan çalıştırılacak hazır geri dönüş planı değildir.** Uygulama ekibi program, yapılandırma ve veritabanı şeması uyumluluğunu doğrulamadan eski sürüme dönmeyin. Migration'lar nedeniyle yalnız ikili dosyayı geri almak yeterli olmayabilir.

## 10. İş bitince paylaşılacak sonuç

Aşağıdaki raporu parola, bağlantı dizesi veya anahtar eklemeden doldurup iletin:

```text
Alan adı: bioindex.net
Program dosyası / SHA-256 eşleşmesi:
Panel program durumu:
Ana adres Kapsora giriş ekranını açıyor mu:
/health HTTP kodu ve yanıtı:
/health/ready HTTP kodu ve yanıtı:
panel initialized logu görüldü mü:
Configured field-encryption mode (ON/OFF):
Migration veya bağlantı hatası var mı:
Sandbox içinden PostgreSQL erişimi:
Sandbox içinden /run/clamav/clamd.ctl erişimi:
HOME kalıcı mı, özel depolama izinleri doğru mu:
Yeniden başlatma sonrası sonuç:
Otomatik başlatma ve yedekleme durumu:
Varsa engel / sır içermeyen hata mesajı:
```
