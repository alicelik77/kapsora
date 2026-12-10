# Demo kullanılabilirlik provası

Yayınlanan yeni sürüm etkinleştirildikten ve uygulama sayfası yenilendikten sonra bu listeyi elle gözden geçirin. Uygulamadaki test hesabı/rol seçicisinde aşağıdaki mevcut hesapları seçin; parola veya gerçek kullanıcı bilgisi bu notta tutulmaz. Prova sırasında kayıt oluşturmayın, göndermeyin, onaylamayın, iptal etmeyin veya ödeme işlemi yapmayın. Örnek kayıtları yalnızca görüntüleyin.

## Kullanılacak test hesapları

- **`member.a` — Hak sahibi:** Kendi geri ödeme başvurularını görüntülemek için.
- **`billing.a` — Burak Faturalama:** Claim listesi, durumu ve mobil görünüm için.
- **`provider.a` — Pelin Sağlayıcı:** Vaka ve vaka bölümlerinde gezinme için.

## Prova adımları

### 1. Üye: geri ödeme tutarlarını ve adımları anlama

- `member.a` ile **Geri ödemelerim** sayfasını açın; bir satırı ve ardından başvuru ayrıntısını görüntüleyin.
- Satırda **İstenen** tutar ile varsa **Onaylanan** tutarın ayrı gösterildiğini kontrol edin. Onaylanan tutar sıfırsa da sıfır görünmelidir; istenen tutarın yerine geçmemelidir.
- Başvuru ayrıntısında mevcut durumu ve **Sonraki adım** bilgisini bulun. Bu metnin başvurunun o anki durumuna uygun olduğunu kontrol edin.
- Daha eski kayıtlar varsa **Daha fazla göster** ile listeyi genişletin. İlk liste yüklemesi başarısız olursa **Başvuruları yeniden yükle**; sonraki kayıtlar yüklenemezse **Sonraki başvuruları yeniden dene** seçeneğini bulun. Yüklenmiş satırların ekranda kaldığını kontrol edin.
- Taslak bir başvuruda makbuz okuması başarıyla tamamlanıp tarama temiz çıkmadıysa **Gönder** kullanılamamalıdır. Okuma hatası gösterilirse **Makbuz durumunu yeniden dene** yolunu bulun. Bu provada gönder düğmesine basmayın.

### 2. Sağlayıcı hesabı: vaka bölümlerinde gezinme ve filtreye dönüş

- `provider.a` ile vaka listesini açın ve bir durum filtresi seçin.
- Listeden bir vakayı açıp **Vaka bölümleri** bağlantılarını kullanın: **Muayeneler**, **Belgeler**, **Tedavi raporları**, **Yatış** ve erişiminiz varsa **Claim'ler**.
- Bağlantı seçildiğinde aynı vaka sayfasında ilgili bölüme geçildiğini ve bölüm başlığının görülebildiğini kontrol edin. Hesabınızın izin vermediği bölümler görünmeyebilir.
- Vaka listesindeki geri bağlantısını kullanın. Listeye dönünce seçtiğiniz durum filtresinin korunduğunu doğrulayın.

### 3. Faturalama hesabı: claim durumu ve dar ekran

- `billing.a` ile **Claim'ler** sayfasını açın. Bir kaydın durumunu ve açıklanan sonraki adımı okuyun; claim'in **Faturaya hazır** olması tek başına fatura veya ödeme oluştuğu anlamına gelmez.
- **Durum** filtresinden bir seçenek belirleyin. Bir sonucu açıp tarayıcının **Geri** düğmesiyle listeye dönün; filtreli listenin korunduğunu kontrol edin. Sonuç yoksa filtreyi temizleme yolunu bulun.
- Aynı listeyi dar telefon penceresinde veya mobil cihazda açın. Her kaydın bağlantısı, durumu ve sonraki adımı okunabilmeli; sayfada yatay taşma olmamalıdır.
- Sonraki sayfa varsa devam seçeneğini, yükleme hatasında ise yeniden deneme yolunu bulun. Bu provada claim üzerinde değişiklik veya gönderim yapmayın.

### 4. Yardım ve tanıtım turu

- Üye ve sağlayıcı ekranlarında **Yardım** panelini açın. Yardım başlığının açık sayfayla eşleştiğini kontrol edin. Geri ödeme yardımı istenen/onaylanan tutarları, eski kayıtları yüklemeyi ve makbuz okuma hatasında yeniden denemeyi açıklamalıdır.
- Klinik içerik gösteren vaka veya claim ekranlarında yardım görünüyorsa, gizlenen bilgileri ve görüntüleme kaydını doğru, gündelik ifadelerle anlattığını kontrol edin.
- İlk açılış tanıtım turu görünürse **Turu atla** veya Escape ile kapatın. Yardım panelinden **Tanıtım turunu yeniden başlat** seçeneğini bulun ve turu yeniden açabildiğinizi doğrulayın.
- Yardım panelini Escape ile kapatın; klavye odağının Yardım'ı açan düğmeye döndüğünü kontrol edin.
- Tanıtım turu gerçek alan ve düğmeleri gösterebilir. Bir işlem düğmesi kayıt oluşturacak, gönderecek, onaylayacak veya iptal edecekse basmadan durun; turu kapatın.

## Sonuç notu

Her adım için **Geçti**, **Sorun** veya **Bu hesapta görünmüyor** yazın; sorun varsa sayfa, test hesabı ve görülen durumu ekleyin. Bu prova yalnızca gözden geçirilen ekranları kapsar; tek başına ürünün tamamlandığını veya canlı ortama alındığını göstermez.
