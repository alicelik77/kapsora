# Yedekleme ve geri yükleme

## Normatif hedefler ve kanıt sınırı

Baseline v1.2 §30.4, **RPO ≤5 dakika** ve **felaket kurtarma RTO ≤2 saat** hedeflerini belirtir. §31; sürekli WAL arşivi, haftalık tam ve günlük fark/artımlı yedek, şifreleme, bütünlük kontrolü ve en az üç ayda bir geri yükleme provası gibi referans üretim yaklaşımını tarif eder. Eski runbook taslağındaki 15 dakika / 4 saat değerleri yanlıştı ve §31'e hatalı atfedilmişti. Normatif değerler [baseline §30.4–31](../baseline-v1.2/KAPSORA_Teknik_Proje_Dokumani_v1.2.md#304-slo-ve-alarm) içinde yer alır.

Bu hedefler birer kabul hedefidir; mevcut backup sıklığı, arşiv gecikmesi veya geri yükleme başarısı hakkında kanıt değildir. Bu kılavuzda tarif edilen adımlar çalıştırılmış değildir. Gerçek bir kaynak/geri yükleme hedefinde ölçülen veri kaybı ve süre kaydedilmeden RPO/RTO karşılandı denemez. WP-I10-03'ün tam Ubuntu/systemd/üretim DR çalışması halen **owner tarafından ertelenmiştir**; bu kılavuz düzeltmesi veya olası yerel prova bu ertelemeyi kapatmaz.

## Dağıtım profillerini ayırın

### bioindex.net CelikPanel profili

bioindex.net, API, işçi ve zamanlayıcıyı tek `app/bin/server` programında çalıştıran CelikPanel profilindedir. Dosya deposu S3 değil, uygulamanın özel `$HOME/storage/secure` ve `$HOME/storage/quarantine` alanlarıdır; PostgreSQL'i panel veritabanı operatörü yönetir. Bu profile özel [sunucu kurulum kılavuzunu](../../BIOINDEX-SUNUCU-KURULUM.md) ve [CelikPanel dağıtım kılavuzunu](deploy-celikpanel.md) izleyin.

Bu profilde tutarlı bir kurtarma kümesi için ayrı ayrı korunan ve aynı checkpoint'e bağlanan parçalar şunlardır:

- Panelin kullandığı PostgreSQL yedeği ve checkpoint/zamanı; DB yedekleme/geri yükleme yöntemi veritabanı operatörünün sorumluluğundadır. Uygulama bu iş için `pg_dump`, `pg_restore`, `systemctl` veya başka sistem komutları çalıştırmaz.
- `$HOME/storage` içindeki güvenli ve karantina dosyaları; dizin yapısı ve yetkileriyle birlikte. Yalnızca program dosyasını saklamak yeterli değildir.
- Geri yüklenecek uyumlu `server` sürümü ve panel ortam ayarlarının korumalı kopyası. Gizli değerleri komut satırına veya kontrol raporuna koymayın.
- `KAPSORA_FIELD_ENCRYPTION_ENABLED` modu ile uyumlu şifreleme anahtarı. Şifreleme açıksa `KAPSORA_LOCAL_MASTER_KEY` değerinin aynısı gerekir; kaybı şifreli alanların ve onlara bağlı arama eşleştirmelerinin okunmasını engeller. `KAPSORA_COOKIE_SIGNING_KEY` de korunmalıdır; değerini değiştirmek oturumları etkiler. Şifreleme kapalı kurulumda master key üretilmez veya geri yüklenmez.

Bu profil için pgBackRest systemd birimleri, S3/MinIO kopyası, `mc mirror` ve `postgresql.conf` değiştirme adımları kendiliğinden geçerli değildir. Panelin veritabanı operatörü ve mevcut yedekleme yöntemi belirlenmeden bu komutları çalıştırmayın.

### Ayrı yönetilen Linux/systemd ve obje deposu profili

Aşağıdaki pgBackRest, PostgreSQL WAL ve MinIO/S3 bölümleri, bu bileşenleri gerçekten işleten ve yedek hedeflerini yöneten ayrı bir kurulum içindir. Bu komutlar bioindex.net CelikPanel programına uygulanmaz. Üretim geri yüklemesi kaynağı etkileyebilir; aşağıdaki üretim adımları yalnızca atanmış operatörün onaylı olay prosedürü altında ve uygun yedekler doğrulandıktan sonra kullanılabilir.

## 1. Kaynağı koruyan, izole prova

Bu sıra yalnızca ayrı bir yedek/restore provası içindir. Kaynak veritabanı, kaynak dosyaları ve kaynak ayarları değişmeden kalmalıdır. Asıl production geri yükleme değildir.

1. Prova sahibi ve hedefi belirleyin. Gizli olmayan bir kayıt notuna kaynak kurulum/sürümünü, kaynak DB kimliğini, dosya kökünü, yedek/checkpoint adını ve checkpoint zamanını yazın. Üretim parolası veya anahtar değeri kaydetmeyin.
2. Kaynaktan ayrı, doğrulanmış boş bir hedef DB ve ayrı bir veri dizini/obje kopyası ayırın. Geri yükleme aracının kaynak DB'ye veya kaynak dosya dizinine yazamayacağını ve hedef yollarının sembolik bağlantı/junction üzerinden kaynağa dönmediğini kontrol edin. Aynı ad alanında kaynak üzerine `--delta`, mirror veya restore çalıştırmayın.
3. DB checkpoint'ini ve dosya yedeğini hedefe, her birinin sahibi olan onaylı mekanizmayla geri yükleyin. Kullanılan komutlar bu ortama özgü olduğundan burada varsayımsal `pg_dump`, `pg_restore`, panel API veya sistem komutu verilmemiştir. Kaynakta hiçbir işlem yürütmeyin.
4. Uygulamayı açmadan önce hedef DB ve dosya kopyasının kimliklerini/yollarını, yedek bütünlüğünü, dosya hash'lerini, `secure`/`quarantine` ayrımını ve DB'deki ilgili belge bağlantılarını kontrol edin. Doğru şema ve uyumlu şifreleme modu/anahtar gerekliliklerini sahibinin gizli değerleri göstermeyen kontrolüyle doğrulayın. Sentetik hedefte anahtar yanlışsa veya dosya eksik/bozuksa okuma doğrulaması başarısız olmalıdır.
5. Uygulama doğrulamasından önce işçi/zamanlayıcı ve dış sistem gönderimlerini devre dışı bırakın. CelikPanel'de işçi/zamanlayıcı tek uygulama sürecinin içindedir; ayrı servis komutu varsaymayın. Hedefte çalıştırma ve iş akışını güvenle sınırlama koşulu sağlanamıyorsa uygulamayı başlatmayın. Mümkünse prova ağı dış e-posta, webhook, ödeme ve üretim uçlarına erişmemelidir.
6. Hedef doğrulandığında yalnız sentetik kullanıcı/kurumla okuma, tenant ayrımı, örnek belge çözme ve seçilmiş mutabakat/bakiye tutarlılığı kontrolleri yapın. Üretim hedefinde komut çalıştırmayın veya iş kaydı yazmayın.
7. Kaynak checkpoint zamanı, prova başlangıcı, DB/filesystem geri yükleme başlangıç/bitiş zamanları, ilk doğrulanmış kullanılabilirlik zamanı, geri yüklenen son işlem/sentetik işaretçi, hash ve bulguları yazın. Bu, yalnız o sentetik prova için geçen süreyi gösterir; üretim RPO/RTO, PITR kabiliyeti veya eşzamanlı yazı tutarlılığı kanıtı değildir. Gerçek RPO için olay/checkpoint ile son kurtarılan işlemi; RTO için olay başlangıcı ile doğrulanmış hizmet dönüşünü tanımlı üretim senaryosunda ölçmek gerekir.

Prova sırasında kaynakla hedefi karıştırırsanız, anahtar uyumsuzluğu, beklenmeyen dış bağlantı veya kaynakta değişiklik riski görürseniz durun. Kaynağı silmeyin, üzerine yazmayın ve yedekleri prova temizliği için silmeyin. İzole hedefi temizleme sorumlusu ve yöntemi önceden kaydedilmelidir.

## 2. Ayrı yönetilen PostgreSQL: pgBackRest referans ayarı

Yalnızca PostgreSQL ve işletim sistemi sahibi bu aracı kurup yönetiyorsa kullanılır. Değerler örnektir; yedek deposu ve erişim bilgileri ilgili operatörce belirlenir.

```sh
apt install -y pgbackrest
install -d -o postgres -g postgres /var/lib/pgbackrest /var/log/pgbackrest
```

`/etc/pgbackrest/pgbackrest.conf`:

```ini
[global]
repo1-path=/var/lib/pgbackrest
repo1-retention-full=2
repo1-retention-diff=7
repo1-cipher-type=aes-256-cbc
repo1-cipher-pass=<uzun-rastgele-deger>
process-max=2
log-level-console=info

[global:archive-push]
compress-level=3

[kapsora]
pg1-path=/var/lib/postgresql/18/main
pg1-port=5432
```

`postgresql.conf`:

```ini
archive_mode = on
archive_command = 'pgbackrest --stanza=kapsora archive-push %p'
wal_level = replica
max_wal_senders = 3
```

```sh
systemctl restart postgresql
sudo -u postgres pgbackrest --stanza=kapsora stanza-create
sudo -u postgres pgbackrest --stanza=kapsora check
sudo -u postgres pgbackrest --stanza=kapsora --type=full backup
```

Bu referans örneği WAL arşivini kullanır. `archive_timeout = 300` gibi bir ayar tek başına gerçekleşmiş RPO kanıtı değildir; etkin arşivleme gecikmesi ve son kurtarılan işlem ayrıca ölçülmelidir. Ayrı bir arşiv kopyası için operatör kontrollü, şifreli ikinci depo düşünülebilir; bunu mevcut CelikPanel dosya deposuyla karıştırmayın.

### Üretim PostgreSQL PITR prosedürü — kaynak değiştirir

Aşağıdaki örnek, çalıştırıldığı host'ta servisi durdurur ve PostgreSQL veri dizinine geri yükler. İzole provada kullanmayın. Üretimde yalnızca yetkili olay operatörü; adlandırılmış yedek, korunmuş kaynak kopyası, doğrulanmış hedef zaman ve onaylı geri dönüş planı ile değerlendirebilir.

```sh
systemctl stop kapsora-api kapsora-worker kapsora-scheduler postgresql
sudo -u postgres pgbackrest --stanza=kapsora --delta \
  --type=time --target="<onayli-hedef-zamani>" --target-action=promote restore
systemctl start postgresql
sudo -u postgres psql -c "select pg_is_in_recovery(), now();"
systemctl start kapsora-migrate kapsora-api kapsora-worker kapsora-scheduler
```

Bu komutlar yalnızca belirtilen systemd birimleri gerçekten varsa ve veri yolu/işlem sırası ilgili kurulumla eşleşiyorsa geçerlidir. Üretim restore'sunda session geçersizleştirme, outbox tekrar gönderimi, migration uyumluluğu ve uygulama davranışı ayrıca olay prosedüründe değerlendirilmelidir. Komutun başarıyla dönmesi tek başına kurtarma kabulü değildir.

## 3. Ayrı MinIO/S3 obje deposu

Bu bölüm yalnızca MinIO veya müşteri S3'ü kullanan ve depo hesabı/izinlerini yöneten profiller içindir. `immutable` ve `fiscal` kovalarında sürümleme, ikinci konuma ayrı kopya, checksum ve ilgili nesne kilidi/retention ayarları depo operatörünce doğrulanmalıdır. `mc mirror` ve `mc undo` gibi komutlar hedefe yazabilir veya sürüm seçebilir; izole hedef ve yedek kimliği doğrulanmadan çalıştırmayın. bioindex.net CelikPanel için obje depo varsayımı `$HOME/storage` yerel dosyalarıdır; S3/MinIO bölümü ona uygulanmaz.

## 4. Yapılandırma ve anahtar koruması

Self-managed profilinde environment dosyaları; CelikPanel profilinde panel ortam ayarları yetkili sahiplerince korumalı yedeklenmelidir. Şifreleme açıksa `KAPSORA_LOCAL_MASTER_KEY`, şifreli alanlar ve anahtara bağlı arama eşleştirmeleri için zorunludur. Değerini yedek kaydına veya runbook'a yazmayın. `KAPSORA_COOKIE_SIGNING_KEY` oturum güvenliği için korunur; değişimi oturumları etkileyebilir. Ayar/mod ve anahtarların doğru kaynaktan geri alındığı ayrı doğrulanmalıdır. Şifreleme kapalı profilde olmayan bir master key'i varsaymayın.

## 5. Ayrı yönetilen Linux/systemd profili için prova kontrolü

Bu kontrol listesi tam WP-I10-03/üretim kabulünün yerini tutmaz. Komut ve servis adlarını yalnız gerçek self-managed profile göre uyarlayın.

- [ ] Kaynak ve restore hedefi ayrı DB, ayrı dosya/obje yolu ve ayrı kimlik bilgileriyle doğrulandı.
- [ ] Yedek adı, kaynak checkpoint/zamanı, dosya kopyası/hash'i ve gereken encryption key erişimi kaydedildi; sırlar rapora konmadı.
- [ ] İzole hedefte servisleri başlatmadan önce DB, dosyalar, şema, belge bağlantıları ve `secure`/`quarantine` ayrımı doğrulandı.
- [ ] İşçi/zamanlayıcı ve dış bağlantılar hedef doğrulanana dek kapalı/izole tutuldu.
- [ ] Sentetik login, tenant sınırı, belge erişimi ve seçilen iş verisi mutabakatı çalıştı; kaynak değişmedi.
- [ ] Gerçek kurtarılmış işlem işaretçisi ve ölçülen başlangıç/bitiş zamanları yazıldı. RPO/RTO yalnızca ölçüm doğru olayı ve hizmet dönüşünü kapsıyorsa raporlandı.
- [ ] Hedef temizliği, kaynak ve yedeklerin korunacağı biçimde sorumlu tarafından tamamlandı.

WP-I10-03'ün owner tarafından ertelenmiş Ubuntu/systemd, PITR ve tam DR kabulü ayrı kalır. Bu runbook düzeltmesi ne bir restore provası yapıldığı ne de production RPO/RTO hedeflerinin karşılandığı anlamına gelir.
