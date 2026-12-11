# CelikPanel dağıtımı: bioindex.net

Bu kılavuz, uygulamanın CelikPanel'de çalıştırılması içindir. Uygulama Linux x86_64 (amd64) için tek bir `server` programı olarak derlenir. API, arka plan işçisi ve zamanlayıcı aynı programda çalışır. Program yalnızca panelin verdiği `HOST` ve `PORT` adresinde dinler; HTTPS bağlantısını panelin nginx'i sonlandırır. Uygulama dosyaları yalnızca panelin uygulama verisi klasörü olan `$HOME` altına yazar ve günlükleri standart çıktıya/hataya verir.

## Derleme

Depo kök dizininde, uygulamanın gömülü web varlıklarını içeren kaynak paketini (`source.zip`) kullanarak derleyin. Derleme makinesinde Go 1.27.4 kullanılmalıdır. Aşağıdaki komut Linux amd64 için statik `server` dosyasını depo köküne üretir:

```sh
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o server .
```

`server` dosyasını kendi bilgisayarınızda derleyip sunucuya yükleyin; sunucuda Go, Python veya Node.js kurulu olması gerekmez. Program başlarken veritabanı şema geçişlerini (migration) mevcut `bioindex_net_kapsora_user` hesabıyla ve eşzamanlı çalışmayı önleyen PostgreSQL kilidi altında uygular. Her geçiş ve sürüm kaydı aynı işlemde tamamlanır; yarıda kesilen geçiş geri alınır. Geçiş başarısız olursa program durur. Bu hesap hem geçişlerde hem uygulama çalışırken kullanılır; ek veritabanı rolü, yönetici SQL işlemi veya S3 kurulumu gerekmez. Bağlantı havuzu en fazla 6 bağlantı kullanır. Kurum ayrımı için zorunlu satır güvenliği (FORCE RLS) uygulanır; veritabanı sahibi hesabı şemayı değiştirme yetkisine sahip olmaya devam eder.

## Ortam değişkenleri

[celikpanel.env.example](../../deploy/celikpanel.env.example) dosyasındaki değişkenleri programın **Ortam değişkenleri** ekranına girin. `<password>` ve şifreleme açıksa iki `<64-hex-characters>` yer tutucusunu kendi gizli değerlerinizle değiştirin. Gerçek parolaları örnek dosyaya yazmayın. Parolada URL için özel karakterler varsa `DATABASE_URL` içinde URL kodlaması uygulayın. `DATABASE_URL` ile eski `KAPSORA_DATABASE_URL` takma adı birlikte tanımlanırsa değerleri aynı olmalıdır. `HOST`, `PORT` ve `HOME` değerlerini CelikPanel sağlar.


Veritabanı alanlarının şifrelenmesi varsayılan olarak açıktır: `KAPSORA_FIELD_ENCRYPTION_ENABLED=true`, 64 hex karakterli `KAPSORA_LOCAL_MASTER_KEY` gerektirir. Yeni ve boş veritabanında şifreleme istenmiyorsa `false` seçin ve master key değişkenini tamamen kaldırın. Kapalı seçenekte değerler okunabilir biçimde saklanır; arama ve mükerrer kayıt kontrolleri anahtarsız çalışır.

Seçim kurulum genelindedir; kurum başına ayrı değildir. Veritabanı ilk başlatıldığında seçilen mod ve açık modda anahtarı doğrulayan şifreli bir kontrol değeri kaydedilir; anahtarın kendisi veritabanına yazılmaz. Henüz iş kaydı olmasa da sonradan ayarı değiştirmek mevcut veriyi dönüştürmez; program mod uyuşmazlığını veya yanlış veri anahtarını reddeder. Mevcut veritabanını açık/kapalı modlar arasında dönüştürme işlemi henüz uygulanmamıştır.

Her iki seçenekte de `KAPSORA_COOKIE_SIGNING_KEY` gereklidir. Argon2id parola özetleme, HTTPS, oturum ve yetki denetimleri, özel dosya erişimi ve ClamAV korunur. Disk şifrelemesi ayrı bir katmandır. Şifreleme kapalı kurulmuş bir veritabanıyla, yalnızca şifreli çalışabilen eski program sürümüne geri dönmeyin; geri dönüş sürümü de seçilen modu desteklemelidir.


`STORAGE_BACKEND=local` yerel disk depolamasını seçer. Program başlangıçta `$HOME/storage/quarantine` ve `$HOME/storage/secure` klasörlerini özel erişim izinleriyle oluşturur. `MAX_UPLOAD_MB` varsayılanı 50 olsa da ClamAV akış sınırı nedeniyle taranarak güvenli kabul edilebilecek en büyük dosya 25 MiB'dir; daha büyük dosyalar reddedilir. `STORAGE_BUDGET_MB=1024`, site, e-posta ve veritabanlarıyla paylaşılan hesap genelindeki 10 GB disk kotası içinde uygulamaya ayrılan ihtiyatlı bütçedir; hesap genelindeki kullanımın ölçümü değildir. ClamAV çalışır durumda olmalı ve program hesabı `/run/clamav/clamd.ctl` Unix soketine erişebilmelidir. TCP 3310 bağlantısı gerekmez.

Örnek dosyadaki tüm değerleri panelde tanımlayın; sırları yalnızca panel ekranına girin. Uygulama panelin 512 MiB bellek ve 1 CPU sınırına uygun çalışacak şekilde ayarlanmıştır. SIGTERM geldiğinde istekleri, işçiyi ve zamanlayıcıyı yaklaşık 10 saniye içinde düzenli biçimde durdurur. Bu panel kurulumunda SMTP ile e-posta ve davet gönderimi kapalıdır.

| Değişken | Örnek / açıklama |
|---|---|
| `DATABASE_URL` | `postgres://bioindex_net_kapsora_user:<password>@127.0.0.1:5432/bioindex_net_kapsora?sslmode=disable` |
| `KAPSORA_ENV` | `production` |
| `KAPSORA_FIELD_ENCRYPTION_ENABLED` | Varsayılan `true`; yeni veritabanının ilk başlatmasından önce seçilir |
| `KAPSORA_LOCAL_MASTER_KEY` | Şifreleme açıksa `<64-hex-characters>`; kapalıysa değişkeni kaldırın — gizli değer |
| `KAPSORA_COOKIE_SIGNING_KEY` | `<64-hex-characters>` — gizli değer |
| `KAPSORA_COOKIE_SECURE` | `true` |
| `KAPSORA_PUBLIC_BASE_URL` | `https://bioindex.net` |
| `KAPSORA_INVITATION_LINK_BASE` | `https://bioindex.net` |
| `KAPSORA_INVITATION_DELIVERY_MODE` | Varsayılan `disabled`; yetkili tarafından davet kodu iletimi için `manual` |

### Üye davetini etkinleştirme

Müşteri testinde yeni üyelerin kendi parolalarını belirleyerek hesap açmasını denemek için `KAPSORA_INVITATION_DELIVERY_MODE=manual` seçin; `KAPSORA_INVITATION_LINK_BASE=https://bioindex.net` aynı kalsın. Kaydedip programı yeniden başlatın. Bu ayar SMTP bağlantısı açmaz, e-posta göndermez ve e-posta adresini doğrulanmış saymaz.

Yönetimde **Üye davetleri** ekranından kişi seçilir ve kurumun kimlik doğrulama referansı kaydedilir. Ayrı bir yetkili, aynı kişi ve alıcı bilgilerini kontrol ederek daveti onaylar. Yetkili daha sonra parolasını doğrulayıp tek kullanımlık davet kodunu alır; kodu yalnızca kimliği kurum süreciyle doğrulanmış alıcıya güvenli biçimde iletir. Kod sıradan listelerde görünmez; sayfadan ayrılınca temizlenir. Yeni kod oluşturulması eski kodu geçersiz kılar. Üye kabul ekranında kendi parolasını belirler ve yalnızca davetteki kişi kaydına erişim kazanır. Mevcut bir hesabı başka kişiye bağlama bu akışta desteklenmez.
| `STORAGE_BACKEND` | `local` |
| `MAX_UPLOAD_MB` | `50` (ClamAV sınırı nedeniyle etkin tarama üst sınırı 25 MiB) |
| `STORAGE_BUDGET_MB` | `1024` |
| `CLAMD_SOCKET` | `/run/clamav/clamd.ctl` |
| `HOST`, `PORT`, `HOME` | CelikPanel tarafından sağlanır; `HOST=127.0.0.1` olur. |

Rastgele anahtarları derleme bilgisayarında `go run ./cmd/keygen` komutuyla üretebilirsiniz. Şifreleme açıksa üretilen iki değeri, kapalıysa yalnızca cookie imzalama anahtarını panelde ilgili alanlara girin ve korumalı bir yerde saklayın. Güncellemelerde aynı anahtarları koruyun; ana şifreleme anahtarını değiştirmek mevcut şifreli verilerin okunmasını engeller.

## Panelde kurulumu

### bioindex.net müşteri demosu

Bu site örnek verili müşteri demosudur. `KAPSORA_ENV=production` HTTPS ve oturum korumaları için aynı kalır; demo ayrı ayarla açılır:

```dotenv
KAPSORA_DEMO_ENABLED=true
KAPSORA_DEMO_LOGIN_MODE=password
KAPSORA_DEMO_PASSWORD=<EN_AZ_12_KARAKTERLIK_ORTAK_DEMO_PAROLASI>
```

Parola bir şifreleme anahtarı değildir. İlk açılışta bütün örnek hesaplara aynı ortak demo parolası atanır; ilk girişte parola değiştirme zorunluluğu yoktur. Parolayı yalnız panelde saklayın ve deneme yapacak kişilerle ayrı olarak paylaşın. Uygulama bu değeri sayfaya veya loglara göndermez. Hesap seçicisi kullanıcı adını doldurur; normal giriş formu ortak parolayı ister. Normal kurulumlarda `KAPSORA_DEMO_ENABLED=false` ile seçici ve ilk demo hazırlığı kapalıdır. Bu sürümde sunucuda parolasız doğrudan demo giriş modu desteklenmez.

Yeni veritabanında örnek kurumlar, rol hesapları, hak sahipleri ve işlem senaryoları uygulama tarafından hazırlanır. Veritabanı şeması ve şifreleme kaydının önceden oluşturulmuş olması engel değildir; fakat mevcut kullanıcı veya kurum verisi bulunan, demo olarak işaretlenmemiş veritabanına örnek veri eklenmez. Tamamlanan hazırlık sonraki açılışlarda yeniden çalışmaz; değiştirilmiş parolalar ve rol yetkileri korunur. Başarılı hazırlıktan sonra `KAPSORA_DEMO_PASSWORD` ortam değişkeni kaldırılabilir. Demo kayıtlarını gerçek müşteri verileriyle karıştırmayın.

Bağlantı havuzu demo hazırlığı için en az 3 bağlantı gerektirir; panel programı en fazla 6 bağlantı kullanır. İlk hazırlık sürerken `/health` yanıt verir, `/health/ready` hazırlık tamamlanana kadar 503 döner. Hazırlık hatasında önce panel logundaki nedeni giderin; kurulum işareti veya tabloları elle silmeyin.

### Programı yükleme ve başlatma

1. Derlediğiniz `server` dosyasını sitenin `app/bin/` klasörüne yükleyin (**Dosyalar** sekmesi veya **Erişim** sekmesindeki SFTP) ve dosya iznini `755` yapın.
2. Panelde **bioindex.net** sitesini açın. **Programlar** sekmesinde **Kendi derlediğim bir program** seçeneğini seçin. **app/bin içindeki program dosyası** alanına `server` yazın, **Argümanlar** alanını boş bırakın, **Sağlık yolu** alanına `/health` yazın ve **Oluştur** düğmesine basın.
3. Programın **Ortam değişkenleri** ekranında yukarıdaki değişkenleri tanımlayın.
4. **Yayına al** düğmesine basın.
5. Sonraki güncellemelerde yeni `server` dosyasını derleyin, eskisinin üzerine yükleyin ve **Yeniden başlat** düğmesine basın.

## Yayın sonrası kontrol

`https://bioindex.net/health` adresini açın. HTTP 200 yanıtı ve `ok` metni beklenir. Bu, yalnızca programın çalıştığını denetler; veritabanı, ClamAV veya müşteri kabul testi değildir. `GET /api/v1/admin/dependencies` veritabanı, dosya deposu ve ClamAV durumlarını döndürür. Geçerli oturum, seçilen kurumun UUID değerini taşıyan `X-Tenant-ID` başlığı ve o kurumda `identity.user.manage` yetkisi gerekir. Adresi oturumsuz açmak başarılı kontrol sayılmaz.

Demo modunda ilk hesaplar ve örnek veriler yukarıdaki ayarlarla hazırlanır. Hazırlık tamamlanmadan kullanıcı seçicisinin çalıştığını varsaymayın. EICAR test dosyasıyla gerçek ClamAV daemon denetimi hedef sunucuda ayrıca yapılmalıdır. Yetkili belge yükleme akışında normal bir dosyanın karantinadan güvenli depoya geçişini ve EICAR dosyasının enfekte olarak reddedilip silindiğini doğrulayın. Taranamayan dosya karantinada kalmalı ve indirilebilir olmamalıdır; karantinadaki dosyalar hiçbir zaman herkese açık sunulmaz.
