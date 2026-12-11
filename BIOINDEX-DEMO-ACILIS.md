# bioindex.net demo hesaplarını açma

**Güncel yayın notu (10 Kasım 2026):** `20261110-continuation-rc1` 07:10:21 UTC'de etkin sürüm olarak doğrulandı; sağlık/readiness `ok`/`ready`, üç uygulamanın varlık hash'i eşleşiyor. RC1'in yeni gerçek sunucu salt-okunur kabulü 5 rol ve 58 görünümde geçti. Bu, indirme işlemini veya işletme yazımını kabul etmez. Ayrıntılar için [sunucu kurulum/durum kaydına](BIOINDEX-SUNUCU-KURULUM.md) bakın. Bu açılış belgesindeki 9 Kasım 2026 on hesap giriş kanıtı tarihli tarihi kanıttır; RC1'in iş akışı kabulini göstermez.

### 9 Kasım tarihsel giriş kontrolü

`20261109-panel-demo-rc3` programı yayındayken, **9 Kasım 2026 saat 14:12 (Türkiye)** itibarıyla aşağıdaki 10 demo hesabının tamamında ortak parolayla canlı giriş, kurum seçimi, oturum gerektiren API erişimi ve çıkış doğrulandı. İlk girişte parola değiştirme zorunluluğu yoktur. Bu tarihli kayıt 10 Kasım'da yüklenen `20261110-continuation-rc1` için yeniden başlatma gereğini değiştirmez; mevcut yayın durumu için yukarıdaki güncel nota ve [sunucu durum kaydına](BIOINDEX-SUNUCU-KURULUM.md) bakın.

İlk kontroldeki HTTP 401 hatasının nedeni kayıtlı hesap parolalarının kararlaştırılan ortak parolayla eşleşmemesiydi. Yalnızca demo kurulumuna ait 10 hesabın parolası tek işlemde güncellendi, eski oturumları iptal edildi ve her hesap için denetim kaydı yazıldı. Örnek veriler, yetkiler ve tamamlanmış kurulum kaydı korundu. Kanıt: `tmp/bioindex-deployment/demo-password-recovery-closeout.json`.

Yeni demo destekli program yüklendikten sonra **CelikPanel → Alan Adları → bioindex.net → Programlar → Kapsora → Ortam değişkenleri** bölümüne şu ayarları ekleyin:

| Değişken | Değer |
|---|---|
| `KAPSORA_DEMO_ENABLED` | `true` |
| `KAPSORA_DEMO_LOGIN_MODE` | `password` |
| `KAPSORA_DEMO_PASSWORD` | Kararlaştırdığımız, en az 12 karakterli ortak demo parolası |

Ortak demo parolası, daha önce oluşturduğunuz veri şifreleme ve cookie anahtarlarından farklıdır. Mevcut anahtarları ve `KAPSORA_FIELD_ENCRYPTION_ENABLED` seçimini değiştirmeyin. `KAPSORA_ENV=production` olarak kalsın; demo bu ayrı ayarla açılır. Ortak parolayı giriş sayfasında göstermiyoruz; deneme yapacak kişilere ayrıca iletebilirsiniz.

**Kaydet → Yeniden başlat** işlemini yapın. İlk açılışta örnek hesaplar ve veriler hazırlanır. `https://bioindex.net/health/ready` adresi `ready` yanıtı verdikten sonra giriş sayfasını yenileyin.

Demo listesinde bir hesaba tıklayın. Kullanıcı adı dolacaktır. Panelde belirlediğiniz ortak parolayı girip giriş yapın. Bütün örnek hesaplar aynı parolayla açılır; ilk girişte parola değiştirme zorunluluğu yoktur. Başlangıç ortam değişkenini daha sonra değiştirmek mevcut hesapların parolasını kendiliğinden sıfırlamaz.

Başlıca hesaplar:

| Hesap | Kullanım |
|---|---|
| `admin.a` | Yönetim ve programlar |
| `financial.reviewer` | Mali değerlendirme |
| `payer.approver` | Ödeme onayı |
| `doctor.a` | Tıbbi değerlendirme |
| `sponsor.hr` | İnsan kaynakları görünümü |
| `billing.a` | Sağlayıcı faturalama |
| `provider.a` | Sağlayıcı işlemleri |
| `reservation.a` | Rezervasyon |
| `member.a` | Üye ekranı |
| `staff.member` | Hem çalışan hem üye |

Örnek veriler tamamlandıktan sonra yeniden başlatma bunları sıfırlamaz. Başarılı hazırlıktan sonra başlangıç parolasını panel ortam değişkenlerinden kaldırabilirsiniz. Gerçek kullanıcı/kurum kayıtları bulunan ve demo olarak oluşturulmamış veritabanında hazırlık reddedilir.
