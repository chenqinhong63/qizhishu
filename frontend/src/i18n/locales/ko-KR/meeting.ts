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
    board: {
      meetings: '회의',
      actions: '할 일 보드',
      assignee: '담당자',
      status: '진행',
      overdueOnly: '기한 지남만',
      empty: '조건에 맞는 할 일이 없습니다',
      item: '할 일',
      meeting: '회의',
      due: '기한',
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
      notFound: '이 회의는 존재하지 않거나 삭제되었습니다',
      loadFailed: '회의를 불러오지 못했습니다',
      model: {
        label: '생성에 사용할 모델',
        default: '워크스페이스 기본 대화 모델'
      },
      actions: {
        generate: 'AI로 회의록 생성',
        regenerate: '다시 생성',
        retryGenerate: '다시 생성',
        confirm: '결과 확정',
        unconfirm: '확정 취소',
        archive: '지식 베이스에 보관',
        reArchive: '다시 보관 (문서 업데이트)',
        retryArchive: '보관 다시 시도'
      },
      phase: {
        generatingTitle: '회의록을 생성하는 중…',
        generatingHint: '보통 1분 이내에 끝납니다. 이 페이지를 떠나도 생성은 백그라운드에서 계속됩니다.',
        failedTitle: '생성 실패',
        failedFallback: '모델이 사용할 수 있는 결과를 내지 못했습니다. 다시 시도해 주세요. 원본 녹취록은 그대로 남아 있습니다.',
        archiveFailedTitle: '보관 실패',
        archiveFailedFallback: '보관이 완료되지 않았습니다. 확정된 내용에는 영향이 없으며 다시 시도할 수 있습니다.',
        archivingTitle: '지식 베이스에 보관하는 중…',
        archivedTitle: '지식 베이스에 보관됨',
        openKb: '지식 베이스 열기',
        askKb: '질문하기',
        lockedHint: '회의록이 확정되어 잠겨 있습니다. 수정하려면 먼저 확정을 취소하세요. 다시 보관하면 같은 지식 베이스 문서가 업데이트됩니다.',
        draftHint: '녹취록이 준비되었습니다. 필요하면 모델을 고른 뒤 「AI로 회의록 생성」을 누르세요.',
        needTranscript: '회의록을 생성하기 전에 왼쪽에서 회의 녹취록을 추가하세요.',
        readOnly: '이 회의는 보기만 할 수 있습니다. 편집하려면 작성자 또는 관리자 권한이 필요합니다.'
      },
      tabs: {
        minutes: '회의록',
        actions: '할 일',
        risks: '리스크와 쟁점'
      },
      level: {
        high: '높음',
        medium: '보통',
        low: '낮음'
      },
      source: {
        manual: '직접 추가',
        edited: '수정됨'
      },
      info: {
        title: '회의 정보'
      },
      transcript: {
        title: '녹취록',
        placeholder: '회의 녹취록을 붙여넣거나 입력하세요',
        empty: '아직 녹취록이 없습니다',
        lines: '{count}줄',
        chars: '{count}자',
        staleHint: '녹취록을 수정해도 이미 생성된 회의록과 근거 줄 번호는 자동으로 바뀌지 않습니다. 다시 생성해야 반영됩니다.',
        clearHighlight: '강조 해제'
      },
      evidence: {
        line: '원문 {line}번째 줄',
        lines: '원문 {start}–{end}번째 줄',
        viewLine: '근거 보기 · {line}번째 줄',
        viewLines: '근거 보기 · {start}–{end}번째 줄',
        unlocated: '원문 발췌 (위치를 찾을 수 없음)'
      },
      minutes: {
        summary: '요약',
        summaryEmpty: '아직 요약이 없습니다',
        discussions: '주요 논의',
        conclusions: '결론',
        noDiscussions: '기록된 논의가 없습니다',
        noConclusions: '기록된 결론이 없습니다',
        empty: '아직 회의록이 없습니다. 생성하면 여기에 표시되며, 직접 작성할 수도 있습니다.',
        edit: '회의록 편집',
        topic: '안건',
        topicPlaceholder: '안건 이름',
        points: '논의 요점',
        pointsPlaceholder: '한 줄에 요점 하나',
        conclusion: '결론',
        conclusionPlaceholder: '회의에서 나온 결론',
        hasConflict: '이 결론에는 이견이 있거나 명확히 번복되지 않았습니다',
        conflictNote: '충돌 설명',
        conflictBadge: '충돌',
        addDiscussion: '안건 추가',
        addConclusion: '결론 추가',
        remove: '삭제',
        errors: {
          summaryTooLong: '요약은 최대 {max}자까지 가능합니다',
          topicRequired: '안건 이름을 입력하세요',
          contentRequired: '결론 내용을 입력하세요',
          textTooLong: '텍스트는 최대 {max}자까지 가능합니다',
          tooMany: '항목 수가 한도를 넘었습니다'
        }
      },
      actionItems: {
        add: '할 일 추가',
        addTitle: '할 일 추가',
        editTitle: '할 일 편집',
        empty: '할 일이 없습니다',
        unassignedWarn: '{count}개의 할 일에 명확한 담당자가 없습니다',
        assigneeNone: '미배정',
        assigneeAmbiguous: '담당자 불명확',
        dueNone: '기한 없음',
        dueAmbiguous: '기한 불명확',
        dueRaw: '원문: {raw}',
        deleteConfirm: '할 일 「{title}」을(를) 삭제할까요?',
        fields: {
          title: '할 일 내용',
          detail: '상세 설명',
          assignee: '담당자',
          dueDate: '기한',
          dueDateRaw: '회의에서 말한 시점',
          priority: '우선순위',
          status: '진행 상태'
        },
        placeholders: {
          title: '예: 금요일까지 견적서 발송',
          assignee: '비워 두면 미배정',
          dueDateRaw: '예: 이번 주 금요일까지'
        },
        status: {
          open: '시작 전',
          in_progress: '진행 중',
          done: '완료',
          cancelled: '취소됨'
        }
      },
      risks: {
        add: '추가',
        addTitle: '항목 추가',
        editTitle: '항목 편집',
        deleteConfirm: '「{title}」을(를) 삭제할까요?',
        kinds: {
          risk: '리스크',
          dispute: '쟁점',
          open_question: '확인 필요 사항'
        },
        empty: {
          risk: '리스크가 없습니다',
          dispute: '쟁점이 없습니다',
          open_question: '확인 필요 사항이 없습니다'
        },
        status: {
          open: '미처리',
          confirmed: '확인됨',
          mitigated: '완화됨',
          resolved: '해결됨',
          dismissed: '무시됨'
        },
        fields: {
          kind: '유형',
          title: '제목',
          description: '설명',
          severity: '심각도',
          impact: '영향',
          mitigation: '대응 방안',
          owner: '후속 담당자',
          status: '상태'
        },
        placeholders: {
          title: '한 문장으로 요약'
        }
      },
      form: {
        evidence: '원문 근거',
        lineStart: '시작 줄',
        lineEnd: '끝 줄',
        lineInvalid: '줄 번호는 1 이상의 정수여야 하며, 끝 줄을 입력하려면 시작 줄도 필요합니다',
        lineOrder: '끝 줄은 시작 줄보다 앞설 수 없습니다',
        quote: '원문 발췌 (선택)',
        titleRequired: '필수 항목입니다',
        titleTooLong: '최대 {max}자까지 가능합니다',
        textTooLong: '최대 {max}자까지 가능합니다',
        nameTooLong: '최대 {max}자까지 가능합니다'
      },
      regenerate: {
        title: '회의록을 다시 생성할까요?',
        body: '다시 생성하면 요약, 논의, 결론과 모든 할 일 및 리스크가 교체됩니다. 직접 수정하거나 추가한 내용도 포함됩니다. 되돌릴 수 없습니다.',
        submit: '덮어쓰고 다시 생성'
      },
      confirm: {
        title: '회의 결과를 확정할까요?',
        body: '확정하면 회의록이 잠기고 지식 베이스에 보관할 수 있게 됩니다. 수정이 필요하면 확정을 취소할 수 있습니다.',
        warnUnassigned: '참고: {count}개의 할 일에 명확한 담당자가 없습니다.',
        warnOpen: '참고: 확인 필요 사항 {count}건이 아직 처리되지 않았습니다.'
      },
      unconfirm: {
        title: '확정을 취소할까요?',
        body: '회의록이 다시 편집 가능해지며, 보관하려면 다시 확정해야 합니다.',
        bodyArchived: '회의록이 다시 편집 가능해집니다. 보관된 지식 베이스 문서는 그대로 남고, 다시 확정하여 보관하면 그 문서가 업데이트됩니다.'
      },
      archive: {
        title: '지식 베이스에 보관',
        contents: '요약, 결론 {conclusions}개, 할 일 {actions}개, 리스크 {risks}개를 보관합니다.',
        kb: '대상 지식 베이스',
        kbPlaceholder: '문서형 지식 베이스를 선택하세요',
        kbRequired: '대상 지식 베이스를 선택하세요',
        kbLoadFailed: '지식 베이스 목록을 불러오지 못했습니다',
        noKb: '이 워크스페이스에는 문서형 지식 베이스가 없습니다. 먼저 하나 만드세요.',
        noEmbeddingHint: '임베딩 모델이 설정되지 않은 지식 베이스는 검색할 수 없어 선택할 수 없습니다.',
        folder: '폴더 (선택)',
        folderPlaceholder: '예: 회의록/프로젝트 A',
        extraTags: '추가 태그',
        extraTagsPlaceholder: '입력 후 Enter',
        autoTags: '「회의록」 유형 태그와 프로젝트, 고객, 부서 태그가 자동으로 붙습니다.',
        updatesExisting: '이 회의는 이전에 보관된 적이 있습니다. 다시 보관하면 중복 없이 기존 문서가 업데이트됩니다.',
        submit: '보관',
        success: '지식 베이스에 보관했습니다',
        failed: '보관 실패'
      },
      messages: {
        generateStarted: '생성을 시작했습니다',
        generateFailed: '생성을 시작하지 못했습니다',
        confirmed: '확정했습니다',
        confirmFailed: '확정하지 못했습니다',
        unconfirmed: '확정을 취소했습니다',
        unconfirmFailed: '확정을 취소하지 못했습니다',
        saved: '저장했습니다',
        saveFailed: '저장하지 못했습니다'
      }
    }
  }
}
