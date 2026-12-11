export function earningsCopy(language: string | undefined) {
  return language?.toLowerCase().startsWith('tr')
    ? {
        selectedTitle: 'Seçili hasar dosyası',
        selectedServiceDates: 'Hizmet tarihleri',
        openClaim: 'Hasar dosyasını aç',
        refreshSelected: 'Seçili hasar dosyasını yenile',
        clearSelected: 'Seçimi temizle',
        selectedFigures: 'Seçili hasar dosyasının tutarları',
        selectedFiguresUnavailable: 'Bu hasar dosyası için onaylı tutarlar henüz mevcut değil.',
        periodTitle: 'Dönem toplamları',
        periodScope:
          'Aşağıdaki toplamlar seçili hasar dosyasından bağımsız olarak tarih ve para birimi filtrelerine aittir.',
        refreshPeriod: 'Dönem toplamlarını yenile',
      }
    : {
        selectedTitle: 'Selected claim',
        selectedServiceDates: 'Service dates',
        openClaim: 'Open claim details',
        refreshSelected: 'Refresh selected claim',
        clearSelected: 'Clear selection',
        selectedFigures: 'Selected claim amounts',
        selectedFiguresUnavailable: 'Approved amounts are not yet available for this claim.',
        periodTitle: 'Period totals',
        periodScope:
          'The totals below follow the date and currency filters independently of the selected claim.',
        refreshPeriod: 'Refresh period totals',
      };
}
