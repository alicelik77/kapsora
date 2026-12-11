export function worklistCopy(language: string) {
  return language.startsWith('en')
    ? {
        inspect: 'Inspect record',
        simulatorClock: 'Simulator time',
        viewHint: 'Open a record to review it. Claiming and completing are separate actions.',
        emptyMine: 'No work is assigned to you.',
        emptyUnassigned: 'No unassigned work is waiting.',
        emptyOverdue: 'No overdue work is waiting.',
        emptyAll: 'No work matches this view.',
        showUnassigned: 'See unassigned work',
        clearQueue: 'Clear queue filter',
        queueFilter: 'Queue',
        priority: 'Priority',
        escalatedActionsUnavailable:
          'This item cannot be claimed or reassigned in its current status.',
        recover: 'Recover and assign',
        recoverHint:
          'Assign this escalated item to an authorized operator. Its original deadline and escalation history remain recorded.',
        acknowledge: 'Record as investigated',
        acknowledgeHint:
          'Record the investigation outcome for this reconciliation work item. The historical difference stays on the run; this does not repair a settlement or payment.',
        reasonCode: 'Reason code',
        reasonText: 'Investigation note',
        assigneeActorId: 'Assignee actor ID',
        knownAssignee: 'Choose an operator',
        otherAssignee: 'Or enter an actor ID',
        recovered: 'Escalated item recovered and assigned.',
        acknowledged: 'Investigation recorded. The historical difference remains.',
      }
    : {
        inspect: 'Kaydı incele',
        simulatorClock: 'Simülasyon saati',
        viewHint: 'İncelemek için kaydı açın. Üstlenme ve tamamlama ayrı işlemlerdir.',
        emptyMine: 'Üzerinizde iş yok.',
        emptyUnassigned: 'Bekleyen sahipsiz iş yok.',
        emptyOverdue: 'Geciken iş yok.',
        emptyAll: 'Bu görünümde iş yok.',
        showUnassigned: 'Sahipsiz işlere bak',
        clearQueue: 'Kuyruk filtresini temizle',
        queueFilter: 'Kuyruk',
        priority: 'Öncelik',
        escalatedActionsUnavailable:
          'Bu durumdaki i\u015f \u00fcstlenilemez veya yeniden atanamaz.',
        recover: 'Kurtar ve ata',
        recoverHint:
          'Bu gecikmiş işi yetkili bir çalışana atayın. İlk son tarih ve gecikme geçmişi korunur.',
        acknowledge: 'İncelendi olarak kaydet',
        acknowledgeHint:
          'Bu mutabakat işinin inceleme sonucunu kaydedin. Geçmiş fark raporda kalır; bu işlem tahsilatı veya ödemeyi düzeltmez.',
        reasonCode: 'Gerekçe kodu',
        reasonText: 'İnceleme notu',
        assigneeActorId: 'Atanacak çalışan kimliği',
        knownAssignee: 'Çalışan seç',
        otherAssignee: 'Ya da çalışan kimliği gir',
        recovered: 'Gecikmiş iş kurtarıldı ve atandı.',
        acknowledged: 'İnceleme kaydedildi. Geçmiş fark korunuyor.',
      };
}
