# Ekranlar Ve Özelleştirme

Bir ekran, kart kataloğundan seçilmiş kartların sıralı listesidir. Yönetici görünümündeki beş sayfa (Özet, Kullanım, Kapasite, Envanter, Takımlar) da aynı biçimde tanımlıdır; yeni bir ekran onlar gibi davranır. Bir modelin ya da zamanlanmış işin ayrıntı sayfaları ekran değildir; bkz. “Detay Sayfaları”.

## Ekran Türleri

| Tür | Nerede durur | Kim görür | Nasıl değişir |
|---|---|---|---|
| **Hazır** | Uygulamanın içinde | Editörler her zaman; yöneticiler ve izleyiciler sayfanın ayarına göre | Editör “Bu sayfayı düzenle” ile doğrudan değiştirir; değişiklik uygulamanın kendi diskine yazılır (aşağıda “Yönetici Sayfalarını Düzenleme”). |
| **Ortak** | Azure Repos’taki ekran dosyasında (`AZURE_SCREENS_PATH`) | Herkes; `groups` varsa yalnızca o grupların üyeleri ve editörler | Dosyaya yapılan, gözden geçirilmiş bir commit ile. Uygulama dosyayı `PROJECT_REFRESH_INTERVAL` aralığıyla yeniden okur; yeniden kurulum gerekmez. |
| **Kişisel** | Kullanıcının tarayıcısında (`localStorage`) | Yalnızca o tarayıcı | Arayüzden: “Yeni ekran” ya da “Kopyala ve düzenle”. |

Üç rol vardır: editör (yetki dosyasında `editors`), yönetici (`managers`) ve izleyici (`viewers`). Ekranı ve yönetici sayfalarını yalnızca editörler düzenler; yönetici ve izleyici kendilerine açılmış yönetici sayfalarını ve yöneticiler için hazırlanmış ortak ekranları (`audience: manager`) yalnızca görür. Yönetici rolü verilerde izleyiciyle aynıdır; tek farkı hangi sayfaların listelendiğidir.

Sunucunun tek yazma ucu yönetici sayfalarının ayarıdır (`PUT`/`DELETE /api/pages/<id>`, yalnız editör). Kişisel ekranlar tarayıcıda kalır; bir kişisel ekran herkese açılacaksa “Dışa aktar” ile JSON’u alınır ve ortak dosyaya eklenir.

## Arayüzden Ekran Kurma

1. Sol menüde **Yeni ekran**’a basın ya da bir Ortak ekranda **Kopyala ve düzenle**’yi seçin. (Yönetici sayfaları kopyalanmaz, doğrudan düzenlenir.)
2. Başlık, açıklama, ekranın hangi görünümde listeleneceği (MLOps ya da Yönetici) ve isterseniz sabit namespace’leri girin. Sabit namespace verilen ekran yalnızca onları gösterir; verilmezse üstteki namespace seçimini izler.
3. **Kart ekle** kataloğu açar. Soldaki arama kutusu (ör. “gpu”, “satır”, “harcama”) kartın başlığında, açıklamasında, grubunda, kimliğinde ve veri kaynağında arar; büyük/küçük harf ve Türkçe karakter farkı gözetmez (“satir” “satır”ı bulur). Altındaki grup listesi (**Tümü** ve gruplar) aramaya uyan kart sayılarını gösterir; bir gruba basınca liste o gruba daralır. Ortadaki listede her kartın ne gösterdiği, genişliği (Küçük, Yarım, Tam) ve veri kaynağı yazar; ekranda zaten olan kart “Bu ekranda var” der, yine de eklenebilir. Kaynağı kapalı olan kartın (Thanos, LiteLLM ya da dönem raporu ayarlı değilse) altında bu not çıkar. Sağdaki **Önizleme** seçili kartı ekranın verisiyle ve varsayılan ayarlarıyla gösterir. ↑/↓ ile kartlar arasında gezilir, Enter ya da **Ekle** kartı ekranın sonuna ekler. Katalog açık kalır; art arda birkaç kart eklenebilir, **Bitti** ya da Esc kapatır. Ekran dolunca (en çok 40 kart) **Ekle** kapanır.
4. Her kartta yukarı/aşağı taşıma, genişlik, varsa seçenekler ve kaldırma düğmeleri vardır.
5. **Kaydet** ekranı tarayıcıya yazar. **Dışa aktar** JSON’unu verir, **İçe aktar** yapıştırılan JSON’u doğrulayıp ekler.

## Yönetici Sayfaları

Yönetici görünümünün beş sayfası vardır; her biri tek bir soruyu yanıtlar. Thanos ya da dönem raporu kapalıysa onlara bağlı kartlar gizlenir. Sorunlar sayfalarda değil, üst çubuktaki **sorun** düğmesinde listelenir.

| Sayfa | Kimlik | Soru | Kartlar |
|---|---|---|---|
| **Özet** | `exec` | Nasıl gidiyoruz? | Dönem bölümü (dönem seçici, dönem özeti rakamları, öne çıkanlar); Genel Durum bölümü (envanter özeti, takımlara göre modeller, ilk 6 takım). |
| **Kullanım** | `exec-usage` | Ne kadar kullanılıyor, ne kadara? | Dönem seçici; LLM günlük seyri ve model başına; Batch günlük seyri ve model başına; LiteLLM harcaması. |
| **Kapasite** | `exec-capacity` | GPU yetiyor mu? | GPU türlerine göre doluluk; GPU dönem seyri; GPU’ları tutan projeler. |
| **Envanter** | `exec-inventory` | Neler var? | Tüm modeller ve zamanlanmış işler tek listede (tür, takım, proje, durum, dağıtım ortamı ve GPU kullanımına göre süzülür). Satıra tıklayınca ayrıntı sayfası açılır. |
| **Takımlar** | `exec-teams` | Kim neyi işletiyor? | Takım analizi: takım başına projeler, türlerine göre modeller, sorunlu olanlar ve tutulan GPU. |

0.0.45 ile **Güvenilirlik** (`exec-reliability`) sayfası kaldırıldı; erişilebilirlik, batch takvimi ve motor ayrıntıları MLOps görünümündedir, kartları katalogda durur. Ortak dosyada bu sayfanın yerini alan eski bir ekran yüklenmeye devam eder ama gösterilmez; editörler yönetici sayfalarında bunu söyleyen bir uyarı görür.

## Sorunları Gösterme Ayarı

Sunucu ayarı `MANAGER_SHOW_PROBLEMS` (varsayılan açık) yönetici görünümünün sorunları adlandırıp adlandırmayacağını belirler. Kapalıyken hazır yönetici sayfalarında, yöneticiler için hazırlanmış ortak ekranlarda ve detay sayfalarında, editörler ve viewer’lar için aynı biçimde:

- `problems`, `kpi-open-problems` ve `batch-failures` kartları gösterilmez (ekranın altında “gösterilmiyor” notu da çıkmaz);
- yönetici menüsündeki Özet’te sorun sayısı rozeti olmaz;
- durum şeridi sorun saymaz, yalnızca kaç model ve işin izlendiğini ve kaç modelin hizmet verdiğini söyler;
- envanter özetinde “sorunlu” sayısı yerine çalışanlar ve “diğer” görünür; takım analizinde “Sorunlu” sütunu olmaz.

Listelerde tek tek kayıtların durum rengi ve etiketi kalır. MLOps görünümü bu ayardan etkilenmez. Geliştirme sunucusunda `DEMO_PROBLEMS=off npm run dev` ayarı kapalı hâliyle gösterir.

“Açık sorunlar” kartı ilk satırları gösterir; kartın başlığı, “ve N sorun daha” satırı ve **Tümünü gör** düğmesi bütün sorunları büyük bir pencerede açar: türe ve (biliniyorsa) takıma göre süzülür, aranır, kartla aynı sırada listelenir ve bir satıra tıklamak pencereyi kapatıp o kaydın detay sayfasını açar. Pencere Esc ya da **Kapat** ile kapanır; sorunları gösterme ayarı kapalıyken ne kart ne pencere vardır.

## Filtreler

Listelerde ve yönetici sayfalarında aynı çoklu seçimli filtre kullanılır: filtrenin adı ve seçili değer sayısı bir düğmededir; düğme bir arama kutusu ve onay kutulu bir liste açar. Her seçeneğin yanında, diğer etkin filtrelerle birlikte kaç kayıt bulacağı yazar; hiç kayıt bulmayacak seçenekler soluk görünür ama gizlenmez. Seçilenler tablonun üstünde kaldırılabilir etiketler olarak durur; **Filtreleri temizle** hepsini kaldırır ve bir satır kaç kaydın gösterildiğini söyler (“18 / 120 iş”). Bir filtrenin içinde seçilen değerlerden **herhangi biri**, filtreler arasında **hepsi** aranır.

Seçim adreste durur (`?f=team=Risk&team=Analitik&ns=kredi-skor`); bağlantı paylaşılabilir ve sayfa yenilenince kaybolmaz. Filtre başına en çok 50 değer ve değer başına en çok 200 karakter okunur; bilinmeyen anahtarlar ve veride olmayan değerler yok sayılır. KPI kutucuklarına ve grafik dilimlerine tıklamak aynı filtreleri seçer; eski tek değerli bağlantılar (`?f=failed`) da çalışır. Bir rolün verisinde olmayan alanın filtresi (örneğin takım bilgisi okunmuyorsa Takım) görünmez.

| Sayfa | Filtreler |
|---|---|
| MLOps · Batch | Son çalışma, Sağlık, Image (Mevcut / Bulunamadı / Hata / kontrol yok), Zamanlama (önümüzdeki 24 saatte çalışacak / askıda), Takım, Proje, Girdi ve Çıktı veritabanı ve tablosu, Sunucu, Tablo bilgisi belirsiz |
| MLOps · LLM, ML, Custom Serve | Durum, Sağlık, Takım, Proje, GPU türü (tam GPU’nun adı, her MIG profili, GPU’suz), Runtime, Ölçekleme (KEDA planı var / yok / plana uymuyor), sorunlu pod |
| MLOps · Projeler | Takım, Dağıtım ortamı (her dağıtım ortamında tanımlı / tanımlı değil), Dağıtım ortamı farkı, İçerdiği tür, Eksik (kaynağı eksik, namespace’i olmayan) |
| Yönetici sayfaları | Sayfanın üstünde tek bir çubuk; sayfadaki kartların anladığı filtreler: Tür, Takım, Proje, Durum, Dağıtım ortamı, GPU kullanımı (Envanter), Takımın GPU’su (Takımlar; tür seçimleri ayrıca kalır), GPU türü (Kapasite), Model (Kullanım), Son çalışması sorunlu olanlar (Çalışma takvimi; sorunlar gizliyse yok). |

Yönetici sayfasında çubuk sayfanın bütün verisini daraltır; bir filtreyi anlamayan kartta o filtrenin etkisi yalnızca verinin daralmasıdır. Kullanım satırları takım taşımaz; takım, namespace üzerinden projeden ve modellerden eşlenir. Veritabanı, tablo ve sunucu filtreleri yalnızca MLOps görünümündedir.

GPU’lar her yerde türünün adıyla yazılır: sunucunun verdiği tam GPU adı (`GPU_FULL_NAME`, örneğin “2 × GH200 GPU”) ya da MIG profili (“1 × 2g.20gb GPU”). Ad bilinmiyorsa (Thanos yok ya da eski sunucu) yalnızca “GPU” yazar. Farklı türler tek bir sayıda toplanmaz: “3 GH200 GPU + 2 MIG dilimi”.

## Uzun Listeler

Hiçbir liste sessizce kesilmez. Özet kartlar (takımlar, dil modeli kullanımı, GPU’ları tutan projeler, çalışma takvimi, batch ilerlemesi, açık sorunlar) `limit` verildiğinde ilk satırları gösterir, altında “ve N … daha · Tümünü gör” yazar; bu, verinin tam sayfasını (Takımlar, Kullanım, Kapasite) açar ya da tam sayfası olmayanlarda tümünü büyük bir pencerede gösterir. `limit` verilmeyen çubuk grafikler bütün satırları gösterir; on iki satırdan fazlası sınırlı yükseklikte kaydırılır. Tablolar bütün satırları sayfalara böler (varsayılan 25 satır; tablo kartlarında `limit` sayfa boyutudur): sıralama, filtre ve arama bütün satırlar üzerinde çalışır. Uzun adlar kısaltılır, tam hâli üzerine gelince görünür.

Satırlar aşağı doğru açılmaz. MLOps listelerinde (Batch, modeller, Projeler, LiteLLM) satıra tıklamak ya da Enter ayrıntıyı büyük bir pencerede açar; Batch, model ve Projeler sayfalarında açık ayrıntı adrese yazılır, bağlantısı paylaşılabilir. Yönetici görünümünde bir model ya da işin satırı onun detay sayfasını açar.

Geliştirme sunucusunda `DEMO_SCALE=large npm run dev` örnek veriyi büyütür (yaklaşık 25 takım, 300 model, 200 iş, 75 namespace).

## Detay Sayfaları

Bir kartta model ya da zamanlanmış iş adına tıklayınca onun ayrıntı sayfası açılır. Sayfalar yönetici görünümüne aittir, viewer’lar da açabilir. Bunlar ekran değildir: `replaces` ile değiştirilemez, arayüzden düzenlenemez.

Adresleri paylaşılabilir; iş için “namespace/ad”, model için “namespace/ad/tür” biçimindedir ve `/` işareti `%2F` yazılır. Tür (`InferenceService`, `LLMInferenceService`), aynı adı taşıyan iki farklı model türünü ayırır; türü olmayan eski bir model bağlantısı da açılır ve o addaki ilk modeli gösterir:

```
#/exec-batch?id=kredi-skor%2Fgunluk-skor
#/exec-model?id=kredi-skor%2Fmetin-analiz%2FInferenceService
```

Adres sayfa yenilenince de aynı ayrıntıyı açar. İş ya da model artık yoksa sayfa başlığında “Kayıt bulunamadı” yazar; bağlantıdaki ad sayfada gösterilmez.

**Zamanlanmış iş (`exec-batch`):**

- Durum, son ve sonraki çalışma, son çalışmaların başarısı, önümüzdeki 24 saatteki çalışma sayısı.
- Girdi ve çıktı tabloları: veritabanı, şema, tablo. Sunucu adını yalnızca editörler görür. İş tanımı tabloları birden çok yerde veriyorsa sunucu tablo göndermez; sayfada “Tablo bilgisi belirsiz: iş tanımında birden çok kaynak var” yazar.
- Batch metrikleri, MLOps Batch sayfasının satır ayrıntısında ve `batch-progress` kartında olduğu gibi tek bir şerit hâlinde (aşağıdaki “Batch Metriklerinin Adları”).
- Son çalışmalar ve süreleri.
- Zamanlama (cron ifadesi, saat dilimi) ve önümüzdeki 24 saatin çalışma takvimi.
- Editörler ayrıca Experiment ID ve Limit değerlerini ve **MLOps görünümünde aç** düğmesini görür.

Takvim, cron ifadesinden önümüzdeki 24 saatteki tüm çalışmaları çıkarır; ama ifadeye yalnızca ilk çalışması sunucunun bildirdiği sonraki çalışmayla aynı çıkarsa güvenir. Aynı çıkmazsa ya da ifade okunamazsa yalnızca sunucunun bildirdiği sonraki çalışma gösterilir.

**Model (`exec-model`):**

- Durum, kopya sayısı (hazır / çalışan), GPU ve son 7 günün erişilebilirliği.
- Modelin adresi (endpoint) ve açık sorunları.
- Dil modelinde ayrıca kullanım: istek, token, yanıt süresi, ilk yanıt, kuyrukta bekleme, bekleyen istek ve hata oranı (Thanos gerekir).
- Zamana göre ölçeklenen modelde ölçek planı grafiği.
- Editörler **MLOps görünümünde aç** düğmesini görür.

### Batch Metriklerinin Adları

Batch metrikleri her yerde aynı biçimde gösterilir: “Batch metrikleri · proje bazında” başlığı (projede birden çok iş varsa “(projede N iş)”) ve altında dört eşit hücre. Her hücrede üstte ad, ortada değer, altta kısa bir açıklama vardır; tam sayılar, anlamları ve metrik adları hücrenin üzerine gelince görünür. Metrik sisteminde projeye ait hiçbir değer yoksa şerit gösterilmez; tek bir değer eksikse hücresinde çizgi (—) durur.

| Hücre | Değer | Alt satır | Metrik |
|---|---|---|---|
| Son çalışma | Başarılı ya da Başarısız | metriğe göre | `mlops_batch_job_status` (1 başarılı, 0 başarısız) |
| İlerleme | Yüzde ve ince bir çubuk: işlenen kayıt no / girdi tablosunun son kayıt no | “x / y kayıt” | `mlops_batch_current_offset`, `mlops_batch_input_max_id` |
| Bu çalışmada | Tahmin üretilen satır (“1,6 Mn tahmin”) | Okunan satır ve fark varsa tahminsiz kalan satır (“1,7 Mn satır okundu · 50 B tahminsiz”) | `mlops_batch_total_predicted_rows`, `mlops_batch_current_processed` |
| Toplam tahmin | Tüm çalışmalarda üretilen tahmin | tüm çalışmalar | `mlops_batch_cumulative_predicted_rows_total` |

## Ortamlar

Uygulama birden çok OpenShift kümesini salt okunur görebilir; her küme bir **ortamdır** (ör. “Prod2 (UAT)”, “Prod”). Ortamların nasıl tanımlandığı [Ortamlar](ortamlar.md) belgesindedir. Bu bölüm arayüz tarafını anlatır; aşağıdaki “Dağıtım Ortamları Ve Takımlar” bölümündeki **dağıtım ortamları** ise `values.yaml` dallarıdır, başka bir şeydir (filtrelerde, tablolarda ve ayrıntı sayfalarında “Dağıtım ortamı” diye geçer; adresteki filtre anahtarı eskisi gibi `env`’dir).

- Seçili ortam adresteki `env` parametresidir (ör. `#/exec-usage?env=prod`). Parametre yoksa varsayılan ortam (uygulamanın çalıştığı küme) açılır; eski bağlantılar böylece çalışmaya devam eder. Bilinmeyen ya da kullanıcının göremediği bir ortam adresten silinir ve varsayılan ortam gösterilir.
- Kullanıcı birden çok ortam görebiliyorsa üst çubukta **Ortam** seçimi ve sayfa başlığının yanında ortamın adı görünür (MLOps ve yönetici görünümünde, her rolde). Tek ortam varsa ikisi de görünmez. Yalnız editörlere açılan ortamlar (`editorsOnly`) yönetici ve izleyiciye listelenmez.
- Ortam değiştirmek açık sayfayı, filtreyi ve namespace seçimini korur. Düzenlenen bir sayfada ya da ekranda kaydedilmemiş değişiklik varsa önce sorulur; “İptal” denirse ortam değişmez. Önceki ortamın verisi hemen kaldırılır, yenisinin verisi yüklenir; yenileme döngüsü baştan başlar. Kartlar, ayrıntı sayfaları, ölçek geçmişi, dönem raporu ve LiteLLM sayfaları seçili ortamın verisini gösterir. Ekranlar, sayfa ayarları, paylaşım bağlantıları ve e-posta şablonları ortamlar arasında ortaktır.
- **İndir…**: birden çok ortam varsa ortamın adı her sayfanın başlığına, kimliği dosya adına girer: `mlops-rapor-<ortam>-<sayfa>-<YYYY-MM-DD>.pdf`.
- **Paylaş**: bağlantı seçili ortam için oluşturulur ve pencere bunu söyler (“Prod ortamı için.”). Bağlantıyı açan kişi yalnız o ortamın verisini görür, ortam değiştiremez; birden çok ortam varsa paylaşılan sayfanın altında ortamın adı yazar. **Paylaşım bağlantıları** sayfası ve Paylaş penceresindeki liste, birden çok ortam varsa **Ortam** sütununu gösterir; tüm ortamların bağlantıları aynı listededir ve her biri iptal edilebilir. Yalnız editörlere açık bir ortamda (demoda Sandbox) bağlantı oluşturulamaz, gönderim de o ortamı seçemez; pencere sunucunun nedenini yazar.
- **E-posta raporları**: önizleme seçili ortamın verisiyle çizilir; bir gönderim kendi ortamını adlandırır (E-Posta Raporları bölümü).

Demo sunucusu (`npm run dev`) üç ortam gösterir: “Prod2 (UAT)” (varsayılan), “Prod” (daha büyük; namespace’ler `-prd` ile biter, sayılar ve rakamlar farklı) ve “Sandbox” (küçük, yalnız editör; `DEMO_ROLE=viewer` ile listede yoktur). Açılışta “Prod yönetim özeti” adlı bir Prod bağlantısı eklenir. `DEMO_ENVS=off` tek ortamla çalıştırır.

## Dağıtım Ortamları Ve Takımlar

Takım, her projenin `values.yaml` dosyasındaki `project.team` alanından gelir. Değerler okunmuyorsa ya da alan yazılmamışsa takım bilinmez.

Dağıtım ortamları `values.yaml` dosyasının okunduğu dallardır: önce bu kümenin kendi dalı (`AZURE_VALUES_BRANCH`), sonra `AZURE_VALUES_OTHER_BRANCHES` listesindekiler (örneğin `PROD,PROD2`). Liste boşsa yalnızca kendi dal vardır.

- Yönetici görünümü takımı ve dağıtım ortamını rozet ve sayı olarak gösterir (envanter listesi, ayrıntı sayfaları, **Dağıtım ortamları** ve takım kartları).
- MLOps görünümündeki Projects sayfası, projenin batch tanımlarını (`batchDeploys`) her dağıtım ortamında kendi dağıtım ortamıyla karşılaştırır: Image ID, Experiment ID, zamanlama, açık/kapalı, tablolar ve limit. Tanımlar listedeki sıralarına göre eşlenir; kendi ortamdan farklı değer `≠` ile işaretlenir. Image ID’nin imaj kayıt defterindeki (registry) durumu yalnızca kendi ortam için gösterilir.
- `values.yaml` okunmuyorsa takım ve dağıtım ortamı kartları boş çerçeve göstermez; bilginin okunmadığını söyler.

## Yönetici Sayfalarını Düzenleme

Editör beş yönetici sayfasını doğrudan arayüzden düzenler. Bunun için uygulamanın bir rapor diski olmalıdır (`REPORT_DATA_DIR`); yoksa **Bu sayfayı düzenle** düğmesi kapalıdır ve nedenini (“rapor diski yok”) yazar.

1. Editör, Yönetici görünümünde sayfayı açar ve **Bu sayfayı düzenle**’ye basar.
2. Kartlar eklenir (**Kart ekle**), çıkarılır, sıralanır, genişlik ve seçenekleri değiştirilir. **Kim görebilir** altında Yönetici ve İzleyici kutuları sayfanın kimin menüsünde görüneceğini seçer; MLOps editörleri her sayfayı her zaman görür.
3. **Kaydet** ayarı sunucuya yazar (`PUT /api/pages/<id>`); sayfa hemen herkes için değişir. **Vazgeç** kaydetmeden çıkar.
4. **Varsayılana dön** (onay ister) kaydı siler (`DELETE /api/pages/<id>`): sayfa hazır kartlarına döner ve yönetici ile izleyiciye yeniden açılır.

Ayarlar uygulamanın kendi diskinde, `report.json`’un yanında `pages.json` dosyasında durur. Kartlara dokunmadan yalnız “Kim görebilir” değiştirilirse kart listesi gönderilmez; sayfa hazır (ya da ortak dosyadaki) kartlarını izlemeye devam eder. Boş bir sayfa kaydedilemez.

Geliştirme sunucusunda `DEMO_ROLE=manager` ya da `DEMO_ROLE=viewer` o rolün görünümünü verir; ayarlar bellekte tutulur, `DEMO_PAGE_ROLES=exec-usage=manager,exec-teams=` başlangıç rolleri verir. Varsayılan demo 50 takım, 190 proje, 20 LLM, 60 ML, 30 Custom Serve ve 80 batch işidir (`DEMO_SHAPE`).

Bir sayfanın gösterdiği kartlar şu sırayla seçilir: arayüzden kaydedilmiş kartlar, yoksa ortak dosyada o sayfanın yerini alan (`replaces`) ekran, yoksa hazır kartlar.

Görünürlük bir menü düzenidir, veri sınırı değildir: sunucu `/api/pages` yanıtında yönetici ve izleyiciye yalnızca kendi rolüne açık sayfaları gönderir, ama sayfaların okuduğu veriler (`/api/dashboard`, `/api/insight`, `/api/report`) rolün kendi kurallarıyla herkese aynıdır.

## Ekranı Kimin Göreceği

Bir ortak ekran `groups` alanı taşıyabilir: OpenShift grup adlarının listesi.

- `groups` varsa sunucu ekranı yalnızca bu gruplardan en az birinin üyesine ve editörlere gönderir. Diğer kullanıcılar ekranı hiç almaz, listede de görmez.
- `groups` yoksa ekranı hedef kitlenin (`audience`) izin verdiği herkes görür.
- Sınırı sunucu uygular. Arayüz yalnızca düzenler ve açıklar: ekran düzenleyicisinde yalnız yönetici ekranlarında bulunan “Görebilecek gruplar” alanı vardır; editörler ekranın başlığında da hangi grupların göreceğini okur.
- Kişisel bir ekranın `groups` alanı kendi başına bir şey yapmaz; ekran ortak dosyaya girince geçerli olur.

```json
{ "id": "risk-ozeti", "title": "Risk Özeti", "audience": "manager", "groups": ["risk-yoneticileri"],
  "widgets": [ { "widget": "kpi-models-serving" }, { "widget": "problems", "width": "full" } ] }
```

## Ortak Ekran Dosyası

Dosya, proje listesinin durduğu Azure deposunda ve aynı dalda tutulur. Örnek: [`deploy/screens.example.json`](../deploy/screens.example.json).

```json
{
  "version": 1,
  "metrics": [
    { "id": "bekleyen-istek", "title": "Bekleyen İstek", "unit": "istek", "view": "table",
      "label": "namespace", "query": "sum by (namespace) (vllm:num_requests_waiting)" }
  ],
  "screens": [
    { "id": "kredi-ekibi", "title": "Kredi Ekibi", "audience": "manager", "namespaces": ["kredi-skor"],
      "widgets": [
        { "widget": "kpi-models-serving" },
        { "widget": "problems", "width": "full", "options": { "limit": 10 } },
        { "widget": "metric", "options": { "metric": "bekleyen-istek" } }
      ] }
  ]
}
```

### Kurallar

| Alan | Kural |
|---|---|
| `version` | `1` olmalı. |
| `screens` | En çok 50 ekran. |
| `id` | `^[a-z0-9][a-z0-9-]{0,39}$`, dosya içinde tekil. |
| `title` | 1–60 karakter. `description` en çok 200. Kontrol karakteri olamaz. |
| `audience` | `manager` ya da `mlops`: ekranın listelendiği görünüm. |
| `replaces` | İsteğe bağlı: `exec` (Özet), `exec-usage`, `exec-capacity`, `exec-inventory` ya da `exec-teams`. Ekran o hazır yönetici sayfasının yerini alır (arayüzden kaydedilmiş bir ayar varsa o önce gelir). Eski `exec-reliability` kabul edilir ama gösterilmez. Yalnızca `audience: manager` ekranında bulunabilir; bir sayfanın yerini yalnızca bir ekran alabilir (ikincisi atlanır). |
| `namespaces` | İsteğe bağlı, en çok 50 geçerli namespace adı. |
| `groups` | İsteğe bağlı, en çok 20 OpenShift grup adı; her biri 1–253 bayt, kontrol, biçim ve satır ayırıcı karakteri olamaz. Aynı ad bir kez sayılır. Anlamı için “Ekranı Kimin Göreceği”. |
| `widgets` | 1–40 kart. `widget` katalogdaki kart kimliği, `width` `kpi`, `half` ya da `full`. |
| `options` | En çok 10 anahtar; değerler metin (en çok 100 karakter), sayı ya da `true`/`false`. |
| `metrics` | En çok 20 özel metrik. `view`: `kpi`, `table`, `trend` ya da `bar`. `query` 1–1000 karakter. |

Bilinmeyen alan içeren ya da bir kuralı bozan kayıt atlanır ve ekran sayfalarının üstündeki “Ortak ekranlar” uyarısında nedeniyle listelenir; diğer ekranlar yüklenmeye devam eder. Dosya okunamaz ya da bozuksa son geçerli hâli kullanılır. Aynı kurallar arayüzdeki “İçe aktar” için de geçerlidir. Katalogda olmayan bir kart kimliği “Bilinmeyen kart” olarak görünür.

Ekran tanımı yalnızca veridir: HTML, bağlantı ya da sorgu taşıyamaz.

## Özel Metrikler

Katalogda olmayan bir veri, ortak dosyanın `metrics` bölümünde PromQL ile tanımlanır ve `metric` kartıyla herhangi bir ekrana konur. Özellik varsayılan olarak **kapalıdır**; kurulumda `CUSTOM_METRICS=on` verilince açılır. Kapalıyken dosyadaki metrikler atlanır ve bu, “Ortak ekranlar” uyarısında yazar.

| Alan | Anlamı |
|---|---|
| `view: "kpi"` | Sorgu tek değer döndürür; büyük rakam olarak gösterilir. |
| `view: "table"` | Sorgu birden çok seri döndürür; en büyük 20 seri satır olur. `label`, satır adını veren etikettir. |
| `view: "bar"` | Sorgu birden çok seri döndürür; şu anki değerler yatay çubuk olur, en büyük üstte. En çok 12 çubuk gösterilir, kalanı “Diğer” satırında toplanır. |
| `view: "trend"` | Son 7 gün saatlik eğri. Yalnızca bu görünümle tanımlanan metrik için geçmiş okunur. |

Ekran, `metric` kartının `view` seçeneğiyle metriğin kendi görünümünü değiştirebilir (örneğin tablo olarak tanımlı metriği çubuk gösterir). Eğri için metriğin `trend` olarak tanımlanmış olması gerekir; geçmiş yalnız o zaman okunur.

Güvenlik sınırları:

- Sorgu **yalnızca** bu dosyadan gelir. Tarayıcıdan, kişisel ekrandan ya da içe aktarılan JSON’dan sorgu gelemez; sorgu metni tarayıcıya da gönderilmez.
- Sunucu sorguları kendi zamanlamasıyla çalıştırır (anlık değerler dakikada bir, eğriler beş dakikada bir) ve sonucu bellekten sunar. Sayfa istekleri Thanos’a gitmez.
- Bir sorgunun hatası yalnızca kendi kartında görünür; ayrıntı sunucu günlüğündedir.
- Sınırlar: en çok 20 metrik, sorgu başına 1000 karakter ve 10 saniye, metrik başına en büyük 20 seri, satır adı en çok 120 karakter.

**Ortamlarda.** Özel metrikler her ortamın kendi Thanos’unda (`thanosURL`, yerel ortamda `THANOS_URL`) çalışan PromQL’dir; Kubernetes API’sini hiç kullanmaz. Bu yüzden API’sine [geçici köprü](relay.md#geçici-api-köprüsü) üzerinden ulaşılan bir uzak ortamda da aynen çalışır (Thanos köprüden değil, kendi Route’undan okunur) ve o ortamın API’sine o an ulaşılamasa da (kaynaklar “eşitleniyor” ya da “sorunlu” görünürken) değer verir. `thanosURL`’ü olmayan bir ortamda özel metrik kartları boştur.

**Bilinmesi gereken:** Uygulama Thanos’a `cluster-monitoring-view` yetkisiyle bağlanır. Bu dosyaya commit atabilen kişi, tanımladığı sorgu ile cluster’daki herhangi bir metriği dashboard’a girebilen herkese gösterebilir. Bu yüzden özelliği açma kararı dosyayı düzenleyene değil, uygulamayı kurana aittir (`CUSTOM_METRICS`), ve dosyanın durduğu dalda zorunlu gözden geçirme (branch policy) olmalıdır.

## Dönem Raporu

Dönem raporu kartları (`/api/report`, Thanos ya da LiteLLM ayarlıysa açılır) sayfanın üstündeki **Dönem raporu** düğmeleriyle seçilen döneme göre çizilir: **Haftalık** (son 7 gün), **2 Haftalık** (son 14 gün), **Aylık** (son 30 gün) ve **Yıllık** (seçilen yılın ayları). Seçim bağlantıda (`f=donem=30d`, `f=donem=2026`) durur, paylaşılan bağlantı aynı dönemi açar. Her rakam aynı uzunluktaki önceki dönemle karşılaştırılır; yıl ancak iki yıl da tamamsa karşılaştırılır. Son gün bugündür ve şu ana kadarki değeri taşır.

- Satır, istek, token ve harcama dönemin **toplamıdır**; yıl, aylarının toplamıdır.
- GPU kullanımı ve GPU tahsisi **ortalamadır** (yüzde); yıl, ayların gün ağırlıklı ortalamasıdır ve değişim yüzde puanla (“puan”) yazılır.
- **Öne Çıkanlar** cümleleri yalnız verisi olan rakamlardan kurulur; tahmin olan (ör. token karşılığı kitap sayısı, kitap başına 120 bin token) “yaklaşık” diye yazılır.
- MLOps görünümünün **Genel bakış** sayfası aynı dönem özetini tek satırda gösterir.

## Sayfayı İndirme

Her yönetici sayfasının üst satırında **İndir…** düğmesi vardır. Açılan pencerede sayfada bulunan **konular** (hepsi seçili gelir) ve biçim seçilir:

| Konu | Kartlar |
|---|---|
| Özet | Öne Çıkanlar, dönem özeti, genel durum cümlesi |
| Dil Modelleri (LLM) | dil modeli dönem seyri ve model başına, istek/token/hız/bekleyen/hata kartları, saatlik eğriler, dil modeli kullanımı, motor |
| Batch Modeller | batch dönem seyri ve model başına, çalışma takvimi, ilerleme, hatalar, iş başarısı |
| LiteLLM Harcaması | LiteLLM harcaması ve LiteLLM takım/anahtar/model/kullanıcı kartları |
| GPU ve Kapasite | GPU türleri, doluluk, kullanım, boşta, MIG, plan sapması, GPU dönem seyri |
| Genel Durum | envanter, takımlar, dağıtım ortamları, açık sorunlar, erişilebilirlik, plana uyum, model listesi |
| Diğer | özel metrikler ve bu sürümün tanımadığı kartlar |

Bölüm başlıkları ayrıca indirilmez; dönem ve tarihleri her sayfanın başlığına yazılır.

- **PDF**: tek dosya, A4 yatay. Her konu yeni sayfadan başlar. Her sayfanın başında “MLOps Monitoring · konu · dönem ve tarihleri” (ör. “Son 7 gün · 5 – 11 Aralık 2026”), sayfanın adı, oluşturulma zamanı ve “Sayfa n / N” yazar. Sayfa sonları kart satırlarının arasına konur: bir sayfaya sığan kart hiçbir zaman ikiye bölünmez; yalnız bir sayfadan uzun kart (ör. uzun tablo) satır aralarından bölünür.
- **PNG**: konu başına bir görsel, art arda iner; başlık aynıdır, sayfa numarası yoktur.

Kartlar sayfadaki genişlikleriyle, açık temada ve iki kat çözünürlükte çizilir; seçili dönem, filtreler, ölçüm seçimi ve tablo sıralaması olduğu gibi girer. Düğmeler, dönem seçici, ölçüm seçiciler, sayfalama düğmeleri ve “Tümünü gör” girmez; kaydırılan uzun listelerin yalnız görünen kısmı girer. Dosya adı `mlops-rapor-<sayfa>-<YYYY-MM-DD>.pdf`, PNG’de `mlops-rapor-<sayfa>-<konu>-<YYYY-MM-DD>.png` olur (birden çok ortam varsa `mlops-rapor-` ardından ortamın kimliği gelir, bkz. Ortamlar). Dosya tarayıcıda oluşur, sunucuya bir şey gönderilmez.

Dönem kartlarında: raporun başka günlerde verisi olan bir ölçümün seçilen dönemde hiç verisi yoksa (ör. ayda bir çalışan batch işi, haftalık dönemde) kart **0** ve “bu dönemde tahmin yok” / “bu dönemde veri yok” gösterir; “kaynak bağlı değil” yalnız ölçüm raporun hiçbir yerinde yoksa yazılır. Ortalama olan GPU kartları bu durumda 0 yerine “–” gösterir.

## Paylaşım Bağlantıları

`SHARE_LINKS=on` ise editör, bir yönetici sayfasında ya da yayınlanmış bir yönetici ekranında **Paylaş** düğmesini görür (kapalıyken düğme yoktur). Açılan pencerede:

- **Etiket** (isteğe bağlı, en çok 60 karakter) ve **Süre**: Süresiz (varsayılan), 7 gün, 30 gün, 90 gün ya da **Tarih seç** (seçilen günün sonuna kadar, en çok iki yıl).
- **Bağlantı oluştur** tam bağlantıyı ve gömme kodunu (`<iframe src="…" width="100%" height="900" style="border:0"></iframe>`) kopyalama düğmeleriyle gösterir. Bağlantı **bir kez** gösterilir; sunucu yalnız özetini saklar, kaybedilen bağlantı yeniden gösterilemez, yenisi oluşturulur.
- Altta bu sayfanın bağlantıları listelenir (etiket, oluşturan, oluşturulma, bitiş); **İptal et** onaydan sonra bağlantıyı hemen geçersiz kılar.

`/share#<token>` bağlantısı giriş istemez ve sayfayı bir **izleyicinin** gördüğü gibi gösterir: başlık, dönem seçici, kartlar ve altta “MLOps Monitoring · paylaşılan görünüm · <ortam> · <veri zamanı>” (ortamın adı yalnız sunucuda birden çok ortam varsa yazar). Menü, üst çubuk, düzenleme ve **İndir** yoktur; ayrıntı sayfasına götüren tıklamalar bir şey yapmaz. Dönem ve filtre seçimi yalnız o pencerede kalır. Veriler normal görünüm gibi yenilenir ve yalnız `/api/share/meta`, `/dashboard`, `/insight` ve `/report` adreslerinden, anahtar `X-Share-Token` başlığında gönderilerek okunur; anahtar hiçbir istek adresinde yer almaz. Açık temayla açılır; `?theme=dark` koyu temayı seçer. Bilinmeyen, süresi dolmuş ya da iptal edilmiş bağlantı (açık sayfada da sıradaki yenilemede) yalnız “Bu bağlantı geçersiz ya da süresi dolmuş.” yazar.

Power BI’da **Web içeriği** kutucuğuna gömme kodu yapıştırılır. Sayfanın çerçeve içinde açılması için Power BI’ın adresi `EMBED_ALLOWED_ORIGINS` içinde olmalıdır (ör. `https://app.powerbi.com`); boşsa paylaşılan sayfa hiçbir sitede çerçeve içinde açılmaz.

**Paylaşım bağlantıları** sayfası (MLOps görünümü, Ekranlar menüsü; yalnız editör, `SHARE_LINKS=on` değilse menüde yoktur) tüm bağlantıları tek tabloda listeler: sayfa/ekran (tıklayınca açılır), etiket, oluşturan, oluşturulma, bitiş (“Süresiz” olabilir) ve durum (“Etkin” ya da “Süresi doldu”). En yeni üstte; etiket, sayfa ve oluşturana göre aranır. **İptal et** onaydan sonra bağlantıyı geçersiz kılar. Bağlantının kendisi hiçbir yerde gösterilmez.

Demo sunucusu (`npm run dev`) bağlantıları bellekte tutar, açılışta üç örnek bağlantı (biri süresi dolmuş) koyar; `DEMO_SHARE=off` paylaşımı kapatır.

## E-Posta Raporları

**E-posta raporları** sayfası (MLOps görünümü, Ekranlar menüsü) yalnız editöre açıktır; `MAIL_ENABLED=on` değilse (`GET /api/mail` 404 ya da `enabled: false`) menüde yoktur. Sayfa iki bölümdür.

**Şablonlar**: e-postanın hangi bölümlerden oluşacağı. Üç **Hazır** şablon vardır (Haftalık batch, Haftalık LLM (vLLM), Haftalık LiteLLM); değiştirilemez ve silinemez, **Önizle** ile açılır, **Kopyala** ile kendi şablonunuzun başlangıcı olur. **Yeni şablon** ya da **Düzenle** açılan pencerede:

- **Başlık** (en çok 80 karakter) ve **Dönem**: Günlük, Haftalık, 2 Haftalık, Aylık.
- **Bölümler** yukarıdan aşağı e-postanın sırasıdır: **Yukarı**/**Aşağı** ile sıralanır, **Kaldır** ile çıkarılır; **Bölüm ekle** seçicisinden eklenir (bkz. [E-posta raporları](eposta.md), “Şablon penceresi”; bir tür ortam başına bir kez, en çok 20). İlk N listeleyen bölümlerde **İlk** sayısı (1–20, varsayılan 5) seçilir.
- **Görünüm**: günlük bölümler (Günlük batch tahminleri, Günlük LLM istekleri) **Sütun grafik** ya da **Tablo** (tarih ve değer; LLM’de token sütunu da), model listeleri (En çok tahmin yapan batch işleri, En çok kullanılan LLM modelleri, LiteLLM harcaması) **Yatay çubuk** ya da **Tablo** olarak gösterilir. İlk seçenek bugünkü görünümdür ve şablona yazılmaz; eski şablonlar aynı kalır.
- **Metrik bloğu**, **Bölüm ekle** seçicisinin “Metrik blokları” grubundan metrik ve görünümüyle tek adımda eklenir; birden çok kez eklenebilir ve listede “LLM isteği · Günlük sütun” gibi okunur, metriği, görünümü ve **İlk** sayısı yerinde değişir. Metrikler: Tahmin edilen satır, LLM isteği, İşlenen token, LiteLLM harcaması, LiteLLM isteği, LiteLLM token, GPU kullanımı, Ayrılan GPU. Görünümler: **Toplam ve değişim** (dönemin değeri ve önceki döneme göre değişim), **Günlük sütun**, **Günlük tablo**, **Model başına çubuk** ve **Model başına tablo** (ilk N, varsayılan 5; ad, değer ve pay). GPU metrikleri ortalamadır (%0–100): model başına görünümleri yoktur, toplam yerine dönemin ortalaması yazılır.
- **Önizleme**, sunucunun kaydedilmiş şablondan ürettiği e-postadır; hiçbir yetkisi olmayan bir çerçevede (`sandbox`) gösterilir. Hiç kaydedilmemiş şablonda “Önizleme için kaydedin” yazar; kaydedilmemiş değişiklik varsa önizleme kayıtlı hâli gösterir.
- Bir gönderimin kullandığı şablon silinemez; sunucunun yanıtı pencerede gösterilir.

| Bölüm | İçerik |
| --- | --- |
| Özet | Dönemin ana sayıları ve önceki döneme göre değişim |
| Öne çıkanlar | Yönetici için 4–6 kısa satır, ana sayı kalın |
| Günlük batch tahminleri | Gün gün tahmin edilen satır sayısı (sütun grafik) |
| En çok tahmin yapan batch işleri | Satır sayısına göre ilk N iş |
| Batch sağlığı | Zamanlanmış iş sayısı, son çalışmaların başarı oranı, başarısız işler (ilk N) |
| Günlük LLM istekleri | Gün gün istek sayısı ve token toplamları |
| En çok kullanılan LLM modelleri | İstek ve token sayısına göre ilk N model |
| LLM gecikmesi | Model başına p95 gecikme ve ilk token süresi (ilk N) |
| LiteLLM harcaması | Toplam harcama, model grubu başına harcama, istek ve 1.000 istek maliyeti (ilk N) |
| GPU | Dönemin ortalama GPU kullanımı ve ayırması, profil başına şu anki kapasite |
| Envanter | LLM, ML, Custom ve Batch sayıları, kaçının sağlıklı olduğu |
| Açık sorunlar | Türe göre açık sorun sayısı, ayrıntısız (`MANAGER_SHOW_PROBLEMS` kapalıysa yok) |

**Gönderimler**: hangi şablonun kime, ne zaman gideceği. Tabloda şablon, sıklık (“Her gün 08:30”, “Her pazartesi 09:00”), alıcı sayısı, durum (Etkin/Kapalı), son gönderim ve son hata vardır. **Yeni gönderim** ya da **Düzenle** penceresinde:

- **Şablon**, **Sıklık** (Her gün / Her hafta ve gün), **Saat** (SS:DD, `REPORT_TIMEZONE` saat dilimine göre).
- **Alıcılar** bir listedir (en çok 50): adres yazılıp **Ekle** ya da Enter ile eklenir, birkaç adres virgülle yapıştırılabilir. Her adres hemen denetlenir: biçimi geçerli olmalı ve alan adı `MAIL_ALLOWED_DOMAINS` içindekilerden biriyle tam aynı olmalıdır (alt alan adı sayılmaz). Uymayan adres kırmızı yazıyla gösterilir ve kaydetmeyi engeller; sunucu aynı kuralı ayrıca uygular.
- **Konu** isteğe bağlıdır (en çok 120 karakter, satır sonu olamaz); boşsa “<şablon başlığı> · <tarihler>”.
- **Etkin** kapalıysa gönderim zamanı gelince gönderilmez.

**Şimdi gönder**, alıcı sayısını gösteren bir onaydan sonra gönderimi hemen yapar; sunucu bir gönderimi dakikada en çok bir kez gönderir.

Demo sunucusu (`npm run dev`) şablon ve gönderimleri bellekte tutar; açılışta on hazır şablon, bir özel şablon (Aylık yönetim özeti) ve iki gönderim (pazartesi 09:00 batch, her gün 08:30 LiteLLM) koyar. **Şimdi gönder** e-posta göndermez, yalnız son gönderim zamanını yazar. Hazır şablonların önizlemesi `internal/mail/testdata/<id>.html` dosyalarından gelir; özel şablonunki, Go kuruluysa `go run ./cmd/mailpreview` ile sunucunun kendi kodu ve aynı örnek verilerle üretilir (en çok 10 saniye; olmazsa bölüm adlarını sayan bir yer tutucu gösterilir). `DEMO_MAIL=off` sayfayı kapatır.

## Kart Kataloğu

Kaynak sütunu kartın verisinin nereden geldiğini gösterir: **Küme** (OpenShift, her zaman açık), **Thanos** (`THANOS_URL` gerekir), **LiteLLM** (`LITELLM_URL` gerekir), **Dönem raporu** (ikisinden biri yeter). Kaynağı kapalı olan kartlar ekranda gizlenir ve ekranın altında kaç kartın gösterilmediği yazar.

| Kimlik | Başlık | Kaynak | Genişlik | Seçenekler |
|---|---|---|---|---|
| `status-banner` | Genel durum | Küme | full | |
| `section-period` | Bölüm başlığı · Dönemsel rapor (dönem seçici ve tarihler içinde) | Dönem raporu | full | |
| `section-general` | Bölüm başlığı · Genel durum | Dönem raporu | full | |
| `highlights` | Öne Çıkanlar | Dönem raporu | full | |
| `period-summary` | Dönem özeti | Dönem raporu | full | |
| `period-trend` | Dil modelleri · dönem seyri | Dönem raporu | half | `view` |
| `period-models` | Dil modelleri · model başına | Dönem raporu | half | `view` |
| `period-batch-trend` | Batch modeller · dönem seyri | Dönem raporu | half | `view` |
| `period-batch-models` | Batch modeller · model başına | Dönem raporu | half | `view` |
| `period-gpu-trend` | GPU · dönem seyri | Dönem raporu | half | `view` |
| `period-metric` | Dönem metriği | Dönem raporu | half (`total` ile kpi) | `metric`, `view`, `limit` |
| `period-spend` | LiteLLM harcaması | Dönem raporu | full | `limit` |
| `kpi-models-serving` | Hizmet veren model | Küme | kpi | `type` |
| `kpi-open-problems` | Açık sorun | Küme | kpi | |
| `problems` | Açık sorunlar | Küme | half | `limit` |
| `trend-tiles` | Son 7 günün seyri | Thanos | half | |
| `models` | Model listesi | Küme | full | `type`, `limit` |
| `inventory-summary` | Model envanteri özeti | Küme | full | |
| `kpi-inventory` | Model ve iş sayısı | Küme | kpi | `type` |
| `inventory` | Model envanteri (liste) | Küme | full | `type`, `limit` |
| `environments` | Dağıtım ortamları | Küme | half | |
| `kpi-teams` | Takım sayısı | Küme | kpi | |
| `team-bars` | Takımlara göre modeller | Küme | half | `limit` |
| `team-table` | Takım analizi | Küme | full | |
| `gpu-profiles` | GPU türlerine göre doluluk | Thanos | half | |
| `gpu-profile-namespaces` | GPU’ları tutan projeler | Küme | full | `limit` |
| `kpi-gpu-occupancy` | GPU doluluk | Thanos | kpi | |
| `kpi-gpu-total` | Toplam GPU | Thanos | kpi | |
| `kpi-gpu-requested` | Ayrılan GPU | Thanos | kpi | |
| `kpi-gpu-free` | Boş GPU | Thanos | kpi | |
| `kpi-gpu-utilization` | GPU kullanım oranı | Thanos | kpi | |
| `kpi-gpu-idle` | Atıl GPU | Thanos | kpi | |
| `kpi-model-gpu` | Modellerin kullandığı GPU | Küme | kpi | |
| `gpu-meters` | Kapasite kullanımı | Thanos | full | |
| `gpu-trend` | GPU kapasitesi ve ayrılan | Thanos | half | `range` |
| `gpu-utilization-trend` | GPU kullanım oranı seyri | Thanos | half | `range`, `view` |
| `gpu-namespaces` | Proje alanlarına göre GPU | Küme | full | `limit` |
| `mig` | Paylaşımlı GPU dilimleri (MIG) | Küme | full | |
| `plan-deviation` | Ölçek planından sapma | Thanos | half | |
| `llm-usage` | Dil modeli kullanımı | Thanos | half | `limit` |
| `kpi-requests` | İstek · son 24 saat | Thanos | kpi | |
| `kpi-tokens` | Token · son 24 saat | Thanos | kpi | |
| `kpi-request-rate` | Şu anki yük | Thanos | kpi | |
| `kpi-waiting` | Bekleyen istek | Thanos | kpi | |
| `kpi-running` | İşlenen istek | Thanos | kpi | |
| `kpi-output-rate` | Çıktı hızı | Thanos | kpi | |
| `kpi-error-rate` | Hata oranı | Thanos | kpi | |
| `requests-trend` | Saatlik istek | Thanos | half | `range`, `view` |
| `tokens-trend` | Saatlik token | Thanos | half | `range`, `view` |
| `usage-models` | Modellere göre kullanım | Thanos | full | `limit` |
| `llm-engine` | Dil modeli motorları (vLLM) | Thanos | full | `limit` |
| `kpi-availability` | Erişilebilirlik | Thanos | kpi | |
| `kpi-downtime` | Toplam kesinti | Thanos | kpi | |
| `kpi-plan-compliance` | Plana uyum | Thanos | kpi | |
| `availability` | Modellerin erişilebilirliği | Thanos | full | `limit` |
| `plan-compliance` | Ölçek planına uyum | Thanos | half | |
| `scaling-fleet` | Ölçek planına uyum (ayrıntılı) | Thanos | full | |
| `kpi-batch-success` | Zamanlanmış iş başarısı | Küme | kpi | |
| `kpi-batch-upcoming` | Önümüzdeki 24 saat | Küme | kpi | |
| `batch-calendar` | Çalışma takvimi · 24 saat | Küme | full | `limit` |
| `batch-progress` | Batch ilerlemesi | Thanos | full | `limit` |
| `batch-failures` | Başarısız olan zamanlanmış işler | Küme | half | |
| `batch` | Zamanlanmış iş listesi | Küme | full | `limit` |
| `kpi-litellm-teams` | Geçitteki takım | LiteLLM | kpi | |
| `kpi-litellm-keys` | Aktif anahtar | LiteLLM | kpi | |
| `kpi-litellm-models` | Yayındaki model | LiteLLM | kpi | |
| `kpi-litellm-users` | Geçit kullanıcısı | LiteLLM | kpi | |
| `litellm-teams` | Geçitteki takımlar | LiteLLM | full | `limit` |
| `metric` | Özel metrik | Thanos | half | `metric`, `view` |

`gpu-profile-namespaces` kaynağı Küme olduğu için Thanos yokken de görünür; o zaman yalnızca modellerin tuttuğu GPU ve MIG dilimlerini gösterir. Envanter ve takım kartları, `values.yaml` okunmuyorsa takım ve dağıtım ortamı bilgisinin okunmadığını yazar.

Seçenekler (yalnız bu beş ad kabul edilir; yeni bir ad eklenmez, çünkü 0.0.51 tanımadığı bir adı taşıyan `pages.json`’u kenara alır ve geri dönüşte yayınlar kaybolur):

| Seçenek | Değer |
|---|---|
| `type` | `llm`, `ml` ya da `custom`: yalnızca o türdeki modeller. Envanter kartlarında (`inventory`, `kpi-inventory`) `batch` de olur: zamanlanmış işler. |
| `limit` | Gösterilecek satır sayısı, 1–100. |
| `range` | `day`: eğrinin son 24 saati. Verilmezse son 7 gün. |
| `metric` | `metric` (özel metrik) kartında: ortak dosyadaki özel metriğin `id` değeri. `period-metric` kartında: ölçüm (editörde **Ölçüm**): `rows`, `requests` (varsayılan), `tokens`, `spend`, `gatewayRequests`, `gatewayTokens`, `gpuUtilization` ya da `gpuAllocation`; bilinmeyen değer varsayılana döner. |
| `view` | `metric` (özel metrik) kartında: `kpi`, `table`, `trend` ya da `bar`, metriğin kendi görünümü yerine bu kullanılır. Diğer kartlarda kartın grafiği (editörde **Grafik**); seçim yalnız bunu sunan kartlarda ve yalnız onların değerleriyle görünür, ilk değer varsayılandır (bugünkü görünüm). `requests-trend`, `tokens-trend`, `period-trend`, `period-batch-trend`: `columns` ya da `line`. `gpu-utilization-trend`, `period-gpu-trend`: `line` ya da `columns`. `period-models`, `period-batch-models`: `bars` ya da `table` (model, değer, pay). `period-metric`: `columns`, `line`, `bars`, `table` ya da `total` (tek gösterge: dönemin değeri ve önceki döneme göre değişim); `bars` ve `table` GPU ölçümlerinde yoktur, `columns` olur. Yıllık dönemde seyir kartları her zaman ay başına sütundur. Bilinmeyen değer varsayılana döner. |

## Thanos’tan Okunan Metrikler

| Kart grubu | Metrik |
|---|---|
| GPU kapasitesi ve ayrılan | `kube_node_status_allocatable`, `kube_pod_container_resource_requests`, `kube_pod_status_phase` |
| GPU kullanım oranı, atıl GPU | `DCGM_FI_DEV_GPU_UTIL` (NVIDIA GPU operator) |
| Kullanım ve motor durumu (vLLM) | `vllm:request_success_total` (istek, hata oranı), `vllm:generation_tokens_total`, `vllm:prompt_tokens_total`, `vllm:num_requests_running`, `vllm:num_requests_waiting`, `vllm:kv_cache_usage_perc` (eski adı `gpu_cache_usage_perc`), `vllm:e2e_request_latency_seconds`, `vllm:time_to_first_token_seconds`, `vllm:request_queue_time_seconds`, `vllm:inter_token_latency_seconds` (eski adı `time_per_output_token_seconds`), `vllm:prefix_cache_hits_total`, `vllm:prefix_cache_queries_total`, `vllm:num_preemptions_total` |
| Erişilebilirlik, ölçek planı | `kube_deployment_spec_replicas`, `kube_deployment_status_replicas_available` |
| Batch ilerlemesi ve metrikleri | `mlops_batch_input_max_id`, `mlops_batch_current_offset`, `mlops_batch_current_processed`, `mlops_batch_total_predicted_rows`, `mlops_batch_cumulative_predicted_rows_total`, `mlops_batch_job_status` (0 başarısız, 1 başarılı). Batch işi bu metrikleri kendisi yayımlar; `model_name` etiketi projenin namespace adıdır ve metrikler proje bazında eşleşir. |
| GPU türleri | GPU kapasitesi ve ayrılan metrikleriyle aynıdır. Tam GPU `GPU_FULL_NAME` adıyla (örneğin `GH200`) görünür; MIG dilimleri kendi adıyla (`1g.20gb`). `GPU_SHOWN_PROFILES` (örneğin `1g.20gb,2g.20gb`) gösterilecek MIG dilimlerini sınırlar; boşsa hepsi gösterilir. |

Cluster’da bulunmayan bir metriğin kartı boş kalır ve nedenini yazar; diğer kartlar etkilenmez.

vLLM metrikleri modelle pod adı üzerinden eşleştirilir (`<model>-predictor-…`, `<model>-kserve-…`); böylece model başka bir adla sunulsa da (`--served-model-name`) doğru InferenceService’e bağlanır. Pod adı bu kalıba uymuyorsa sunulan ad ile kaynak adı eşleştirilir. Metriklerin Thanos’a ulaşması için modelin metrik uç noktasının izlenmesi gerekir (OpenShift AI’da modelin “metrics” seçeneği ya da bir ServiceMonitor). Erişilebilirlik, `<model>-predictor` ve `<model>-kserve` adlı Deployment’lar için hesaplanır: en az bir kopyanın ayakta olduğu sürenin payıdır ve bilerek sıfıra indirilen süre kesinti sayılmaz.
