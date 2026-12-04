export default {
  meeting: {
    title: '회의록',
    description:
      '회의 녹취록을 붙여 넣으면 AI가 회의록, 할 일, 위험 요소를 정리합니다. 검토하고 확정한 뒤 지식 베이스에 보관합니다.',
    add: '새 회의',
    searchPlaceholder: '회의 제목 검색',
    status: {
      draft: '초안',
      generating: '생성 중',
      generated: '검토 대기',
      failed: '생성 실패',
      confirmed: '확정됨',
      archived: '보관됨'
    },
    archiveStatus: {
      not_archived: '미보관',
      archiving: '보관 중',
      archived: '보관됨',
      failed: '보관 실패'
    },
    filters: {
      status: '상태',
      archiveStatus: '보관',
      project: '프로젝트',
      customer: '고객',
      department: '부서',
      dateRange: '회의 날짜',
      dateFrom: '시작일',
      dateTo: '종료일',
      reset: '필터 초기화'
    },
    columns: {
      title: '회의',
      date: '날짜',
      dimensions: '프로젝트 / 고객 / 부서',
      status: '상태',
      archive: '보관',
      actionItems: '할 일',
      risks: '위험',
      updatedAt: '수정 시각',
      actions: '작업'
    },
    unassigned: '{count}건 담당자 미지정',
    list: {
      total: '회의 {total}건',
      empty: '아직 회의가 없습니다',
      emptyHint: '회의를 만들고 녹취록을 붙여 넣으면 회의록을 생성할 수 있습니다.',
      noMatch: '필터와 일치하는 회의가 없습니다'
    },
    actions: {
      open: '열기',
      delete: '삭제'
    },
    deleteConfirm: '회의 "{title}"을(를) 삭제할까요? 이미 지식 베이스에 보관된 문서는 삭제되지 않습니다.',
    messages: {
      loadFailed: '회의 목록을 불러오지 못했습니다',
      createFailed: '회의를 만들지 못했습니다'
    },
    create: {
      title: '새 회의',
      fields: {
        title: '회의 제목',
        date: '회의 날짜',
        project: '프로젝트',
        customer: '고객',
        department: '부서',
        participants: '참석자',
        transcript: '녹취록'
      },
      placeholders: {
        title: '예: 엔터프라이즈 에디션 주간 회의',
        project: '선택 사항',
        customer: '선택 사항',
        department: '선택 사항',
        participants: '이름을 입력하고 Enter',
        transcript: '여기에 녹취록을 붙여 넣으세요. 비워 두었다가 나중에 작업 화면에서 추가할 수도 있습니다.'
      },
      transcriptCount: '{count} / {max}',
      importFile: '텍스트 파일 가져오기',
      importHint: '일반 텍스트(.txt, .md), 최대 {max}자.',
      fileReadFailed: '파일을 읽을 수 없습니다',
      fileNotText: '.txt 및 .md 파일만 가져올 수 있습니다',
      fileTooLong: '파일이 {max}자 한도를 초과합니다',
      titleRequired: '회의 제목을 입력하세요',
      titleTooLong: '제목은 최대 {max}자까지 입력할 수 있습니다',
      dimensionTooLong: '최대 {max}자',
      transcriptTooLong: '녹취록은 최대 {max}자까지 입력할 수 있습니다',
      submit: '초안 만들기'
    },
    workbench: {
      notFound: '존재하지 않거나 삭제된 회의입니다',
      loadFailed: '회의를 불러오지 못했습니다',
      pendingNotice: '검토 작업 화면(회의록, 할 일, 위험, 확정 및 보관)은 다음 단계에서 제공됩니다.',
      transcriptLength: '녹취록 {count}자'
    }
  }
}
