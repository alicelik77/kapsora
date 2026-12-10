# MEDIGAP çevrimdışı özellikler — müşteri deneme kılavuzu

Bu kılavuz, Kapsora'daki yerel ve yapılandırılabilir iş akışlarını sentetik tenant, kişi ve yapılandırmalarla denemek içindir. Gerçek banka bağlantısı, banka onayı/yanıtı veya mali fatura düzenleme içermez. PDF'ler Kapsora kayıt özetidir; mali belge değildir. Örnek miktar ve fiyatları MEDIGAP tarifesi olarak yorumlamayın.

**Sürüm durumu:** RC2 demo ortamında etkin. Beş kullanıcı rolünün masaüstü/telefon kontrolleri ve imzalı belge akışı geçti. Örnek verilerle denemeye hazır.

## 1. Yönetici: tarihli profiller ve onaylı rapor zorunluluğu

Her testte sentetik tenant, program, katalog hizmeti ve test kişilerini kullanın. Taslak oluşturma ve etkinleştirme işlemlerini farklı yetkili kullanıcılar yapmalıdır.

1. Backoffice'te **Programlar** (`/programs`) sayfasından test programını açın. **Yatış hizmet miktarı profilleri** bölümünde hizmet, geçerlilik başlangıç/bitiş tarihi, IANA saat dilimi, kaynak referansı ve **Miktar hesabı** alanlarını doldurun. `Başlangıç ve bitiş dahil takvim günü` veya `Açık miktar` seçin ve **Taslak oluştur**'u kullanın. Taslak için başka bir yetkili **Yayınla** işlemini yapsın.
2. Profilin sonradan değişmediğini görün: yeni tarihli bir kuralı önceki profili seçerek oluşturun; liste eski sürüm ile yeni sürümün başlangıçta kesildiğini göstermeli. Önceden kabul edilmiş yatış satırının miktarı ve profil sürümü değişmemelidir.
3. Backoffice **Yönetim → Tıbbi rapor ayrıntı şemaları** (`/admin/medical-report-detail-schemas`) altında **Hizmet raporu gereklilikleri** bölümünü açın. Program, hizmet, rapor türü/alt türü, şema sürümü, tarih aralığı ve kaynak referansı girip **Taslak oluştur**'un. Başka yetkili **Etkinleştir**'sin. Sonraki sürümde **Önceki etkin sürüm** seçilerek yeni başlangıçtan itibaren önceki gerekliliğin sona erdiği kontrol edilebilir.

## 2. Sağlayıcı ve klinik inceleme: yatış, rapor ve provizyon

1. **Vakalar** (`/cases`) altında sentetik kişiyle vaka açın. Program için rapor zorunluysa, yatış isteğinden önce doğru türde, geçerli ve **onaylı** sentetik hekim raporu oluşturun. Yatış formundaki **Onaylı hekim raporu** seçicisinden raporu bağlayın. Hizmet raporu gerekliliği olan claim satırında ayrıca claim ekranının klinik rapor seçicisini deneyin. Eksik, yanlış kapsamlı veya onaylanmamış raporla gönderimin reddedildiğini ve hiçbir hak düşülmediğini; uygun rapor seçildiğinde devam ettiğini doğrulayın. Bu seçiciler klinik yetkili içindir.
2. Yatışı **Yatış** (`/stays/{id}`) ayrıntısından açın. Yetkili klinik kullanıcı **Hizmet ekle** ile her hizmeti yalnızca bir kez eklesin. Takvim günü profilinde **Hizmet başlangıç tarihi** ve **Hizmet bitiş tarihi (dahil)** girin; örneğin 23.00'te başlayıp ertesi gün 01.00'de biten yatışta, iki sivil tarihe yayılan hizmet için önizleme 2 gün olmalıdır. **Açık faturalama miktarı** profilinde miktarı girin. **Ana yatış hizmeti** yatış onayını kullanır; ek hizmette **Bu hizmeti onaylayan yetki** alanından o hizmet için ayrıca onaylanmış yetki seçin. **Hizmetleri kaydet**'ten sonra **Faturalama miktarı** ile **Hak edişten düşülen miktar** alanlarını ayrı kontrol edin. Örnekte faturalama miktarı 2 olabilirken NIGHT hak düşümü 1 kalır; bunlar farklı kanıtlardır.
3. Bir hizmeti tekrar eklemeyi veya ek hizmette kendi onayı olmayan yetkiyi kullanmayı deneyin; kayıt reddedilmelidir. Taburcu sonrası satırlarda miktar ve profil sürümünün sabitlendiğini kontrol edin.
4. Talep/yetki ayrıntısında **Provizyon PDF oluştur** ile PDF üretip indirin. Aynı revizyonu yeniden indirin. İmzalı tarama mevcutsa **İmzalı tarama (isteğe bağlı)** seçicisinden, aynı talebe bağlı temiz HEALTH belgesini seçip **İmza teslimini kaydet**'i kullanın. Bu kayıt alıcı imzasının toplandığına dair beyanı saklar; elektronik imza doğrulaması değildir. Tarama yüklemesinden imza kaydına kadar tam tarayıcı akışı ayrıca doğrulanmalıdır.

## 3. Fatura, icmal, arama ve düzeltme/tekrar

1. Sağlayıcı **Faturalar** (`/billing/invoices`) listesinde **Oluşturma tarihi başlangıcı**, **Oluşturma tarihi bitişi**, **Oluşturan ara** ve **Oluşturan** filtrelerini deneyin. Tarihler tenant yerel günleridir; fatura tarihiyle karıştırmayın. Faturayı açın (`/billing/invoices/{id}`), **Elektronik fatura numarası** alanına sentetik yerel numara kaydedin ve **Fatura özetini PDF indir**'i kullanın. Elektronik numara fatura referansından ayrıdır; çıktı mali fatura değildir.
2. Sağlayıcı portalında **Hakediş ve fatura** (`/billing/batches`) içinden icmal oluşturun/açın (`/billing/batches/{id}`), **İcmal özetini PDF indir**'i deneyin. İcmal karar ekranında da oluşturma tarihi ve oluşturan filtrelerini kontrol edin. Arama sonuçlarının kapsamı kullanıcı/kurum yetkisine bağlıdır.
3. Bir claim incelemeci tarafından iade edilirse ayrıntıda **Düzeltme sürümü** bölümünün açıldığını kontrol edin: önceki gönderilmiş sürüm değişmeden kalır; değişiklik taslak sürümdedir. Ayrı bir tamamlanmış sentetik vaka üzerinden **Yeni taslak olarak tekrarla**'yı deneyin. Yeni hizmet tarihini onaylayın; tutarlar boş başlar, yeni kaynağın yetki/rapor/tanı bağlantıları kullanılır ve eski claim kendiliğinden değişmez. Taslağı oluşturmadan sayfadan ayrılmak kayıt yaratmamalıdır.

## Beklenen sınırlar ve kanıtlar

- Profil hizmeti, yetki, rapor türü, kaynak referansı, fiyat ve sentetik kişiler test ortamının yapılandırmasıdır; bu kılavuz herhangi bir MEDIGAP tarifesi veya gerçek kod listesi önermez.
- Bir Kapsora **Onaylandı** kararı dış banka kabulü anlamına gelmez. Provizyon ve fatura/icmal PDF'leri işlem özetidir. Harici aktarım, canlı banka yanıtı, muhasebe ve yedekleme bu denemenin dışında kalır.
- Teknik kapsam ve sınırlar: [Q/R bütünleşme makbuzu](../delegation/medigap-stay-report-integration-20261111.md), [provizyon makbuzu](../delegation/medigap-provision-20261111.md), [tekrar/düzeltme makbuzu](../delegation/medigap-repeat-correction-20261111.md), [fatura/icmal makbuzu](../delegation/medigap-billing-closure-20261111.md), [arama makbuzu](../delegation/medigap-search-filters-20261111.md).
