# Tek sunucuya kurulum (Ubuntu 24.04 LTS, konteynersiz)

Boş bir sunucudan çalışan sisteme. Komutlar `root` ya da `sudo` ile çalıştırılır. Bu
kılavuz `docs/runbooks/deployment-layout.md` içindeki yerleşimi uygular; dosyalar `deploy/` altındadır.

## 0. Ön koşullar

- Ubuntu 24.04 LTS (ya da Debian 12), 4 vCPU / 8 GB RAM / 100 GB disk pilot için yeterli.
- Bir alan adı (`kapsora.example.com`) sunucunun IP'sine yönlendirilmiş; 80/443 açık.
- Değişmez müşteri-test artefaktı `kapsora-customer-test-<sürüm>.tar.gz` ve operatörün bağımsız kanaldan aldığı beklenen SHA-256 özeti.
- Python 3 (paket preflight aracı için).
- Müşterinin SMTP aktarıcısı ve varsa S3 uyumlu deposu bilgileri.

## 1. Sistem hazırlığı

```sh
apt update && apt full-upgrade -y
apt install -y ufw curl gnupg lsb-release unattended-upgrades
ufw default deny incoming; ufw default allow outgoing
ufw allow 22/tcp; ufw allow 80,443/tcp; ufw enable
timedatectl set-timezone Europe/Istanbul
```

## 2. PostgreSQL 18

```sh
install -d /usr/share/postgresql-common/pgdg
curl -o /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc https://www.postgresql.org/media/keys/ACCC4CF8.asc
echo "deb [signed-by=/usr/share/postgresql-common/pgdg/apt.postgresql.org.asc] https://apt.postgresql.org/pub/repos/apt $(lsb_release -cs)-pgdg main" > /etc/apt/sources.list.d/pgdg.list
apt update && apt install -y postgresql-18
sudo -u postgres psql -c "CREATE ROLE kapsora_owner LOGIN PASSWORD '<güçlü parola>';"
sudo -u postgres psql -c "CREATE ROLE kapsora_app LOGIN NOBYPASSRLS PASSWORD '<güçlü parola>';"
sudo -u postgres psql -c "CREATE DATABASE kapsora OWNER kapsora_owner;"
```

`/etc/postgresql/18/main/postgresql.conf`: `listen_addresses = 'localhost'`,
`password_encryption = scram-sha-256`; `pg_hba.conf` içinde yalnız `scram-sha-256`.
Yönetilen PostgreSQL kullanılıyorsa bu adım yerine bağlantı bilgileri alınır.

## 3. ClamAV

```sh
apt install -y clamav clamav-daemon clamav-freshclam
sed -i 's/^#\?TCPSocket .*/TCPSocket 3310/; s/^#\?TCPAddr .*/TCPAddr 127.0.0.1/' /etc/clamav/clamd.conf
systemctl enable --now clamav-freshclam
systemctl restart clamav-daemon
```

İlk imza indirmesi birkaç dakika sürer; `systemctl status clamav-daemon` ile bekleyin.

## 4. MinIO (müşterinin S3 deposu yoksa)

```sh
useradd --system --home-dir /var/lib/minio --shell /usr/sbin/nologin minio
install -d -o minio -g minio /var/lib/minio /opt/minio/bin /etc/minio
# scripts/native/versions.json içindeki sürüm ve SHA-256:
curl -fsSL -o /opt/minio/bin/minio "<versions.json: minio.linux-amd64.url>"
echo "<versions.json: sha256>  /opt/minio/bin/minio" | sha256sum -c
chmod 0755 /opt/minio/bin/minio
printf 'MINIO_ROOT_USER=%s\nMINIO_ROOT_PASSWORD=%s\n' '<kullanıcı>' '<güçlü parola>' > /etc/minio/minio.env
chmod 0600 /etc/minio/minio.env; chown root:minio /etc/minio/minio.env
install -m 0644 deploy/systemd/minio.service /etc/systemd/system/
systemctl daemon-reload && systemctl enable --now minio
```

Kovalar (`quarantine`, `secure`, `exports`, `immutable`, `fiscal`) `mc` ile açılır;
`immutable` ve `fiscal` sürümlemeli olmalıdır. Konsola (9001) yalnız SSH tüneliyle girin.

## 5. KAPSORA

```sh
cd /path/to/reviewed-kapsora-source-checkout
ARCHIVE=/path/to/kapsora-customer-test-VERSION.tar.gz
EXPECTED_SHA256=independently-delivered-64-hex-digest
python3 deploy/verify_customer_test_release.py "$ARCHIVE" --sha256 "$EXPECTED_SHA256"
sudo bash deploy/install.sh "$ARCHIVE" --sha256 "$EXPECTED_SHA256"
/opt/kapsora/bin/keygen            # iki anahtar üretir
nano /etc/kapsora/api.env          # CHANGE_ME değerleri: DB URL (kapsora_app), anahtarlar
nano /etc/kapsora/migrate.env      # kapsora_owner URL
sudo bash deploy/install.sh "$ARCHIVE" --sha256 "$EXPECTED_SHA256"   # yapılandırma sonrası: migrate + servisler
systemctl status kapsora-api kapsora-worker kapsora-scheduler
curl -s http://127.0.0.1:8080/health/ready
```

Doğrulayıcı ve yükleyiciyi arşivden bağımsız, incelenmiş kaynak checkout'undan veya ayrıca teslim edilmiş güvenilir araçlardan çalıştırın. Doğrulanmamış arşivden `deploy/` betikleri çıkartıp çalıştırmayın. Beklenen özeti arşivle aynı kaynaktan almayın; SHA-256 arşiv bütünlüğünü denetler, yayıncı kimliğini doğrulamaz. Bağımsız teslim edilen özet dosyası kullanılacaksa `--sha256 "$EXPECTED_SHA256"` yerine `--sha256-file /path/to/independently-delivered.sha256` verilebilir. Doğrulayıcı Python 3 standart kütüphanesini kullanır ve ağ erişimi gerektirmez. Tam manifest, arşivdeki her dosyanın boyut/hash değeri, payload kümesi, platform ve ikili dosya denetimleri yükleyiciden önce tamamlanır. Başarısız preflight'ta kurulu dosyalar ve servisler değiştirilmeden işlem durmalıdır. Aynı arşivi doğrulama ve yükleme boyunca koruyun.

`--no-restart` ikili ve web dosyalarını kurar, servisleri durdurmaz, migration çalıştırmaz ve servis başlatmaz/yeniden başlatmaz. Bu seçenek kurulumla servis durumunu değiştirmek istemediğiniz bakım planlarında kullanılır; yeni dosyaların etkin olması ayrıca kontrollü operatör adımı gerektirir.

Yükleyici tüm sürüm dosyalarını tek atomik işlem olarak değiştirmez ve otomatik tam rollback sağlamaz. Kurulum bir dosya değişiminden sonra hata verirse servis durumunu ve kurulu dosyaları inceleyin; önceki değişmez artefaktla kontrollü düzeltme planlayın. Şema ileri yönlüdür ve geri alınmaz.

`systemd-analyze verify /etc/systemd/system/kapsora-*.service` uyarı vermemelidir.

İlk yönetici hesabı:

```sh
sudo -u kapsora env $(grep -v '^#' /etc/kapsora/api.env | xargs) /opt/kapsora/bin/seed account admin "Sistem Yöneticisi" admin@musteri.example
```

Parola bir kez yazılır; ilk girişte değiştirilmesi zorunludur.

## 6. Reverse proxy

nginx:

```sh
apt install -y nginx certbot python3-certbot-nginx
install -m 0644 deploy/nginx/kapsora.conf /etc/nginx/sites-available/kapsora.conf
install -d /etc/nginx/snippets && install -m 0644 deploy/nginx/snippets/kapsora-proxy.conf /etc/nginx/snippets/
sed -i 's/kapsora.example.com/<alan adı>/g' /etc/nginx/sites-available/kapsora.conf
ln -sf /etc/nginx/sites-available/kapsora.conf /etc/nginx/sites-enabled/kapsora.conf
rm -f /etc/nginx/sites-enabled/default
certbot --nginx -d <alan adı>
nginx -t && systemctl reload nginx
```

Caddy tercih ediliyorsa `deploy/caddy/Caddyfile` → `/etc/caddy/Caddyfile`, alan adını
değiştirip `systemctl reload caddy`; sertifikayı Caddy kendisi alır.

Sunulan tek sunuculu nginx veya Caddy kurulumunda API'yi yalnızca yerel vekilin erişebildiği
`KAPSORA_HTTP_ADDR=127.0.0.1:8080` adresinde tutun. `/etc/kapsora/api.env` içinde
`KAPSORA_TRUSTED_PROXY_CIDRS=127.0.0.1/32,::1/128` ayarlayıp `kapsora-api` servisini yeniden
başlatın. Bu ayar varsayılan olarak boştur; bu durumda bütün isteklerde TCP eşinin adresi
kullanılır. Yalnızca vekilin gerçek kaynak adreslerini ekleyin; geçersiz CIDR veya `/0`
uygulamanın başlamasını engeller. Her iki vekil şablonu da istemcinin gönderdiği `X-Real-IP`
başlığını kendi doğrudan TCP eşinin adresiyle değiştirir. API bu başlıktan yalnızca tek bir IP
değerini ve yalnızca kendi TCP eşi güvenilen listedeyse kabul eder. Başlık eksik, bozuk veya
tekrarlıysa TCP eşinin adresi kullanılır. `X-Forwarded-For` ve `Forwarded` hız sınırı anahtarını
ve denetim kaydındaki kaynak adresini etkilemez. Bu sözleşme tek vekil geçişi içindir; ek
giriş vekili kullanmadan önce ayrı bir adres güven politikası doğrulanmalıdır. nginx'in kendi
giriş hız sınırı 429 döndürür; bu yanıt API'nin problem JSON gövdesini veya `Retry-After`
başlığını sağlamaz.
nginx şablonu, giriş isteğinin `Origin` denetiminde açık portun karşılaştırılabilmesi için
tarayıcıya görünen `Host` başlığını portuyla birlikte API'ye iletir.

Üç uygulama tek alan adında yayınlanır: yönetim paneli `/`, sağlayıcı portalı `/portal/`, üye
uygulaması `/uye/`. Tek alan adı tek oturum çerezi demektir; kişi hangisinden girerse girsin,
hesabının görevli olduğu uygulamaya yeniden parola sormadan geçer (tek giriş). Derlemeler bu
yollara göre üretilir (`VITE_BASE_PATH` ile değiştirilebilir); uygulamaları ayrı alan adlarına
koymak tek girişi bozar, çünkü oturum çerezi tek bir alan adına bağlıdır.

## 7. Doğrulama

- `https://<alan adı>/portal/` ve `https://<alan adı>/uye/` kendi giriş ekranlarını açar; bir
  sağlayıcı hesabıyla `/` üzerinden girildiğinde `/portal/`a geçilir.
- `https://<alan adı>/` backoffice giriş ekranı; `https://<alan adı>/health/ready` dışarıdan
  404 (yalnız localhost).
- Giriş → tenant → Kurumlar listesi; `journalctl -u kapsora-api -f` içinde `request_id`
  akıyor, hata yok.
- `curl -I https://<alan adı>/` başlıklarında HSTS, CSP, `X-Frame-Options: DENY`.

## 8. Güncelleme ve geri alma

```sh
ARCHIVE=/path/to/kapsora-customer-test-VERSION.tar.gz
EXPECTED_SHA256=independently-delivered-64-hex-digest
sudo bash deploy/install.sh "$ARCHIVE" --sha256 "$EXPECTED_SHA256"
```

Sıra: api/worker/scheduler durur → `kapsora-migrate` çalışır → servisler başlar. Şema
ileri yönlüdür (ADR-016); sorun çıkarsa düzeltme yeni bir sürümle ileriye doğru yapılır.
İkilileri geri almak gerekirse önceki doğrulanmış artefaktı `--no-restart` ile kurup, operatörün
kontrollü servis geçişini ayrıca yapın; şema geri alınmaz. `--no-restart` migration çalıştırmaz.

## 9. Günlük işletme

| İş | Komut |
|---|---|
| Servis durumu | `systemctl status 'kapsora-*'` |
| Günlükler | `journalctl -u kapsora-api --since -1h` |
| Migration sürümü | `sudo -u kapsora env $(grep -v '^#' /etc/kapsora/migrate.env \| xargs) /opt/kapsora/bin/migrate version` |
| Yedek | [backup-restore.md](backup-restore.md) |
| Güvenlik güncellemeleri | `unattended-upgrades` açık; PostgreSQL büyük sürüm geçişi planlı yapılır |

## Readiness after dependency failures

`GET /health/live` checks that the API process can answer HTTP. `GET /health/ready`
checks PostgreSQL, authenticated HEAD access to both configured document buckets, and
clamd PING concurrently within a two-second budget. Bucket probes do not read or write
documents. A missing/inaccessible bucket or unavailable scanner returns 503 with
`SERVICE_NOT_READY` and the failed dependency names; credentials and upstream errors are
not returned. Restoring the dependency restores readiness on the next probe.

Use readiness for traffic admission and liveness for process supervision. Do not restart
an otherwise live API repeatedly because its scanner or storage service is unavailable.
When updating an existing installation, restart the API through the operator's normal
deployment procedure before expecting the additional checks. No database migration or
new configuration variable is needed. This probe does not prove that the worker is
draining jobs; monitor outbox age and scan backlog separately during M10.
