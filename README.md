# MLOps Monitor

MLOps Monitor, OpenShift üzerindeki yapay zekâ platformunu tek adresten izleyen salt okunur bir dashboard’dur. LLM ve ML modellerini, batch işlerini, GPU kapasitesini, kullanımı ve LiteLLM gateway’ini bir arada gösterir. Platformu işleten MLOps ekibi ayrıntılı teknik görünümü, yöneticiler ise Kubernetes terimi içermeyen sade sayfaları kullanır. Giriş OpenShift hesabıyla yapılır; uygulama izlediği hiçbir sisteme yazmaz.

![MLOps Monitor yönetici görünümü: Özet sayfasında haftalık dönem raporu (batch satırı, LLM isteği ve token, LiteLLM harcaması, GPU kullanımı), öne çıkanlar ve sol menüde veri kaynaklarının durumu. Görseldeki veriler demo verisidir.](docs/img/genel-bakis.png)

## Neler Yapar

- **MLOps görünümü:** LLM, ML ve Custom Serve modelleri, batch işleri (CronWorkflow, son çalışmalar, girdi ve çıktı tabloları), projeler, KEDA ölçek planına uyum ve Nexus imaj kontrolü. Ayrıntı: [Özellikler](docs/ozellikler.md#mlops-görünümü).
- **Yönetici görünümü:** Özet, Kullanım, Kapasite, Envanter ve Takımlar sayfaları. Editör bu sayfaları uygulamada düzenler ve hangi rolün hangi sayfayı göreceğini seçer: [Yönetici Görünümü](docs/ozellikler.md#yönetici-görünümü).
- **Dönem raporu:** haftalık, iki haftalık, aylık ve yıllık rakamlar; her rakam bir önceki dönemle karşılaştırılır: [Dönem Raporu](docs/donem-raporu.md).
- **LLM, batch, GPU ve LiteLLM:** vLLM motor metrikleri, batch metrikleri, GPU ve MIG profilleri, LiteLLM anahtar, takım ve model erişimi: [Özellikler](docs/ozellikler.md).
- **Ortamlar:** birden çok OpenShift kümesi tek ekrandan, salt okunur izlenir: [Ortamlar](docs/ortamlar.md).
- **Paylaşım bağlantısı:** bir ya da birden çok yönetici sayfası girişsiz bir bağlantıyla gösterilir ve Power BI panosuna konabilir: [Paylaşım Bağlantısı Ve Power BI](docs/paylasim.md).
- **Zamanlanmış e-posta raporları:** editör şablon tasarlar, günlük ya da haftalık gönderim kurar (varsayılan kapalı): [E-Posta Raporları](docs/eposta.md). Örnek aşağıda.
- **PNG ve PDF:** her yönetici sayfası konu konu PDF ya da PNG olarak indirilir: [Sayfayı İndirme](docs/donem-raporu.md#sayfayı-i̇ndirme).
- **Özel ekranlar:** kart kataloğundan kurulan hazır, ortak (Git’ten) ve kişisel ekranlar: [docs/ekranlar.md](docs/ekranlar.md).
- **Roller:** editör her şeyi görür ve düzenler; yönetici ve izleyici yalnız Yönetici görünümünü görür. Roller OpenShift gruplarından gelir: [Kim Hangi Ekranı Görür](docs/ozellikler.md#kim-hangi-ekranı-görür).

### Örnek Rapor: Haftalık Ekip Özeti

On hazır şablondan biri: MLOps ekibine pazartesi sabahı giden, geniş (960 px) düzende haftanın özeti. Üstte toplamlar, altında yan yana batch, LLM ve LiteLLM grafikleri, işlerin durumu, en çok kullanılan modeller, GPU, açık sorunlar ve yanıt süreleri. Görseldeki veriler demo verisidir.

<a href="docs/img/eposta-ekip-ozeti.png"><img src="docs/img/eposta-ekip-ozeti.png" alt="Haftalık Ekip Özeti e-postası: dönem toplamları, yan yana günlük batch, LLM ve LiteLLM grafikleri, zamanlanmış işlerin durumu, en çok kullanılan modeller, GPU, açık sorunlar ve yanıt süreleri (demo verisi)" width="720"></a>

## Güvenlik Ve Salt Okunur Çalışma

Uygulama cluster’da ve konuştuğu sistemlerde (Azure Repos, Nexus, Thanos, LiteLLM) hiçbir şeyi oluşturmaz, değiştirmez ya da silmez. ServiceAccount’un ClusterRole’ünde yalnızca `list` ve `watch` vardır; bütün HTTP ve Kubernetes istemcileri `GET` ve `HEAD` dışındaki istekleri göndermeden reddeder.
Uygulama yalnızca kendi diskindeki üç dosyaya yazar: `report.json`, `pages.json` ve `mail.json`. Açıkça açılırsa e-posta raporları da gönderir.
Giriş OpenShift OAuth ile zorunludur. Erişim, yetki dosyasındaki OpenShift gruplarıyla verilir. Tek istisna, editörün açıkça oluşturduğu paylaşım bağlantılarıdır.
Kod, imaj ve kurulum bağımsız bir güvenlik incelemesinden geçti; bulgular ve testleri [docs/guvenlik-incelemesi.md](docs/guvenlik-incelemesi.md) içindedir.
Katmanların ayrıntısı: [Salt Okunur Çalışma Ve Güvenlik](docs/salt-okunur.md).

## Belgeler

| Belge | İçerik |
|---|---|
| [SETUP.md](SETUP.md) | Kurulum özeti, adım adım canlıya alma rehberi, OpenShift kurulumu, sürümler ve konfigürasyon anahtarları. |
| [docs/ozellikler.md](docs/ozellikler.md) | MLOps ve Yönetici görünümleri, kim hangi ekranı görür, ekran yayınlama, LiteLLM, performans, durum kuralları. |
| [docs/donem-raporu.md](docs/donem-raporu.md) | Dönem raporunun rakamları, kaynakları ve saklanması; sayfayı PDF ve PNG olarak indirme. |
| [docs/paylasim.md](docs/paylasim.md) | Paylaşım bağlantısı ve Power BI. |
| [docs/eposta.md](docs/eposta.md) | Zamanlanmış e-posta raporları. |
| [docs/ortamlar.md](docs/ortamlar.md) | Birden çok OpenShift kümesini (ortamı) izleme. |
| [docs/relay.md](docs/relay.md) | Geçici API köprüsü: uzak kümenin API portu (`6443`) açılana kadar Route (`443`) üzerinden salt okunur erişim. |
| [docs/ekranlar.md](docs/ekranlar.md) | Özel ekranlar: kart kataloğu, ekran dosyası biçimi, özel metrikler. |
| [docs/salt-okunur.md](docs/salt-okunur.md) | Salt okunur çalışmanın katmanları ve güvenlik özeti. |
| [docs/guvenlik-incelemesi.md](docs/guvenlik-incelemesi.md) | Güvenlik incelemesinin bulguları, düzeltmeleri ve kabul edilen riskler. |
| [docs/gelistirme.md](docs/gelistirme.md) | Yerel geliştirme, testler, build ve paketlerin görevleri. |

## Sürümler

Her imaj sürümü, Template ile uyumu, geri dönüş notları ve imaj digest’leri [SETUP.md, Sürümler](SETUP.md#sürümler) tablosundadır. Kurulum için [SETUP.md](SETUP.md)’den başlayın.

## Geliştirme

```sh
cd web && npm ci && npm run dev              # arayüz dummy verilerle, http://localhost:5173
go test ./...                                # Go testleri
```

Go 1.26 ve Node.js 22 gerekir. Bütün komutlar ve paketler: [docs/gelistirme.md](docs/gelistirme.md).
