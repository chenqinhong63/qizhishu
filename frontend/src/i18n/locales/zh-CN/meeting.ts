export default {
  meeting: {
    title: '会议纪要',
    description: '粘贴会议转写文本，由 AI 整理纪要、待办与风险，人工审阅确认后归档到知识库。',
    add: '新建会议',
    searchPlaceholder: '搜索会议标题',
    status: {
      draft: '草稿',
      generating: '生成中',
      generated: '待审阅',
      failed: '生成失败',
      confirmed: '已确认',
      archived: '已归档'
    },
    archiveStatus: {
      not_archived: '未归档',
      archiving: '归档中',
      archived: '已归档',
      failed: '归档失败'
    },
    filters: {
      status: '状态',
      archiveStatus: '归档',
      project: '项目',
      customer: '客户',
      department: '部门',
      dateRange: '会议日期',
      dateFrom: '开始日期',
      dateTo: '结束日期',
      reset: '重置筛选'
    },
    columns: {
      title: '会议',
      date: '日期',
      dimensions: '项目 / 客户 / 部门',
      status: '状态',
      archive: '归档',
      actionItems: '待办',
      risks: '风险',
      updatedAt: '更新时间',
      actions: '操作'
    },
    unassigned: '{count} 项未分配',
    list: {
      total: '共 {total} 场会议',
      empty: '还没有会议',
      emptyHint: '新建会议并粘贴转写文本，即可生成会议纪要。',
      noMatch: '没有符合筛选条件的会议'
    },
    board: {
      meetings: '会议',
      actions: '待办看板',
      assignee: '负责人',
      status: '进度',
      overdueOnly: '只看逾期',
      empty: '没有符合条件的待办',
      item: '待办',
      meeting: '来源会议',
      due: '截止日期',
    },
    actions: {
      open: '打开',
      delete: '删除'
    },
    deleteConfirm: '确定删除会议「{title}」吗？已归档到知识库的文档不会被删除。',
    messages: {
      loadFailed: '加载会议列表失败',
      createFailed: '创建会议失败'
    },
    create: {
      title: '新建会议',
      fields: {
        title: '会议标题',
        date: '会议日期',
        project: '项目',
        customer: '客户',
        department: '部门',
        participants: '参会人',
        transcript: '转写文本'
      },
      placeholders: {
        title: '例如：企业版需求周会',
        project: '选填',
        customer: '选填',
        department: '选填',
        participants: '输入姓名后按回车',
        transcript: '在此粘贴会议转写文本。也可以先留空，稍后在工作台补充。'
      },
      transcriptCount: '{count} / {max}',
      importFile: '导入文本文件',
      importHint: '纯文本（.txt、.md），最多 {max} 字。',
      fileReadFailed: '无法读取该文件',
      fileNotText: '仅支持导入 .txt 和 .md 文件',
      fileTooLong: '文件超过 {max} 字上限',
      titleRequired: '请输入会议标题',
      titleTooLong: '标题最多 {max} 个字符',
      dimensionTooLong: '最多 {max} 个字符',
      transcriptTooLong: '转写文本最多 {max} 个字符',
      submit: '创建草稿'
    },
    workbench: {
      notFound: '该会议不存在或已被删除',
      loadFailed: '加载会议失败',
      model: {
        label: '生成所用模型',
        default: '空间默认对话模型'
      },
      actions: {
        generate: 'AI 生成纪要',
        regenerate: '重新生成',
        retryGenerate: '重新生成',
        confirm: '确认结果',
        unconfirm: '撤回确认',
        archive: '归档到知识库',
        reArchive: '再次归档（更新文档）',
        retryArchive: '重试归档'
      },
      phase: {
        generatingTitle: '正在生成会议纪要…',
        generatingHint: '通常不到一分钟。可以离开此页，生成会在后台继续。',
        failedTitle: '生成失败',
        failedFallback: '模型未能给出可用结果，请重试。原始转写文本完好保留。',
        archiveFailedTitle: '归档失败',
        archiveFailedFallback: '归档没有成功，已确认的内容未受影响，可以重试。',
        archivingTitle: '正在归档到知识库…',
        archivedTitle: '已归档到知识库',
        openKb: '前往知识库',
        askKb: '开始问答',
        lockedHint: '纪要已确认并锁定。如需修改，请先撤回确认；再次归档会更新同一篇知识库文档。',
        draftHint: '转写文本已就绪，选择模型后点击「AI 生成纪要」。',
        needTranscript: '请先在左侧补充会议转写文本，再生成纪要。',
        readOnly: '你只能查看这场会议。编辑需要创建人或管理员权限。'
      },
      tabs: {
        minutes: '会议纪要',
        actions: '待办事项',
        risks: '风险与争议'
      },
      level: {
        high: '高',
        medium: '中',
        low: '低'
      },
      source: {
        manual: '手动添加',
        edited: '已编辑'
      },
      info: {
        title: '会议信息'
      },
      transcript: {
        title: '转写文本',
        placeholder: '粘贴或输入会议转写文本',
        empty: '还没有转写文本',
        lines: '{count} 行',
        chars: '{count} 字',
        staleHint: '修改转写文本不会自动更新已生成的纪要和证据行号，需要重新生成才会刷新。',
        clearHighlight: '取消高亮'
      },
      evidence: {
        line: '原文第 {line} 行',
        lines: '原文第 {start}–{end} 行',
        viewLine: '查看证据 · 第 {line} 行',
        viewLines: '查看证据 · 第 {start}–{end} 行',
        unlocated: '原文摘录（无法定位）'
      },
      minutes: {
        summary: '会议摘要',
        summaryEmpty: '暂无摘要',
        discussions: '核心讨论',
        conclusions: '会议结论',
        noDiscussions: '暂无讨论内容',
        noConclusions: '暂无结论',
        empty: '还没有纪要内容。生成后会显示在这里，也可以手动填写。',
        edit: '编辑纪要',
        topic: '议题',
        topicPlaceholder: '议题名称',
        points: '讨论要点',
        pointsPlaceholder: '每行一条要点',
        conclusion: '结论',
        conclusionPlaceholder: '会议形成的结论',
        hasConflict: '该结论存在冲突或未被明确推翻',
        conflictNote: '冲突说明',
        conflictBadge: '存在冲突',
        addDiscussion: '添加议题',
        addConclusion: '添加结论',
        remove: '移除',
        errors: {
          summaryTooLong: '摘要最多 {max} 个字符',
          topicRequired: '议题名称不能为空',
          contentRequired: '结论内容不能为空',
          textTooLong: '内容最多 {max} 个字符',
          tooMany: '条目数量超过上限'
        }
      },
      actionItems: {
        add: '添加待办',
        addTitle: '添加待办',
        editTitle: '编辑待办',
        empty: '暂无待办事项',
        unassignedWarn: '{count} 项待办没有明确负责人',
        assigneeNone: '未分配',
        assigneeAmbiguous: '负责人不明确',
        dueNone: '未指定截止时间',
        dueAmbiguous: '截止时间不明确',
        dueRaw: '原文：{raw}',
        deleteConfirm: '确定删除待办「{title}」吗？',
        fields: {
          title: '待办内容',
          detail: '补充说明',
          assignee: '负责人',
          dueDate: '截止日期',
          dueDateRaw: '原文时间表述',
          priority: '优先级',
          status: '进度'
        },
        placeholders: {
          title: '例如：周五前发送报价单',
          assignee: '留空表示未分配',
          dueDateRaw: '例如：本周五前'
        },
        status: {
          open: '待开始',
          in_progress: '进行中',
          done: '已完成',
          cancelled: '已取消'
        }
      },
      risks: {
        add: '添加',
        addTitle: '添加条目',
        editTitle: '编辑条目',
        deleteConfirm: '确定删除「{title}」吗？',
        kinds: {
          risk: '潜在风险',
          dispute: '争议点',
          open_question: '待确认事项'
        },
        empty: {
          risk: '暂无风险',
          dispute: '暂无争议',
          open_question: '暂无待确认事项'
        },
        status: {
          open: '未处理',
          confirmed: '已确认',
          mitigated: '已缓解',
          resolved: '已解决',
          dismissed: '已忽略'
        },
        fields: {
          kind: '类型',
          title: '标题',
          description: '描述',
          severity: '严重程度',
          impact: '影响',
          mitigation: '应对建议',
          owner: '跟进人',
          status: '状态'
        },
        placeholders: {
          title: '一句话概括'
        }
      },
      form: {
        evidence: '原文依据',
        lineStart: '起始行',
        lineEnd: '结束行',
        lineInvalid: '行号必须是大于 0 的整数，且填写结束行时必须先填起始行',
        lineOrder: '结束行不能早于起始行',
        quote: '原文摘录（选填）',
        titleRequired: '此项不能为空',
        titleTooLong: '最多 {max} 个字符',
        textTooLong: '内容最多 {max} 个字符',
        nameTooLong: '最多 {max} 个字符'
      },
      regenerate: {
        title: '重新生成纪要？',
        body: '重新生成会替换摘要、讨论、结论以及全部待办和风险，包括你手动修改和添加的内容。此操作不可撤销。',
        submit: '覆盖并重新生成'
      },
      confirm: {
        title: '确认会议结果？',
        body: '确认后纪要会被锁定，之后才能归档到知识库。需要修改时可以撤回确认。',
        warnUnassigned: '注意：有 {count} 项待办没有明确负责人。',
        warnOpen: '注意：还有 {count} 项待确认事项未处理。'
      },
      unconfirm: {
        title: '撤回确认？',
        body: '撤回后纪要回到可编辑状态，需要重新确认才能归档。',
        bodyArchived: '撤回后纪要回到可编辑状态。已归档的知识库文档会保留，重新确认并再次归档会更新这篇文档。'
      },
      archive: {
        title: '归档到知识库',
        contents: '将归档摘要、{conclusions} 条结论、{actions} 项待办和 {risks} 条风险条目。',
        kb: '目标知识库',
        kbPlaceholder: '选择文档类知识库',
        kbRequired: '请选择目标知识库',
        kbLoadFailed: '加载知识库列表失败',
        noKb: '当前空间没有可用的文档类知识库，请先创建一个。',
        noEmbeddingHint: '未配置向量模型的知识库无法被检索，已置灰。',
        folder: '文件夹（选填）',
        folderPlaceholder: '例如：会议纪要/项目 A',
        extraTags: '附加标签',
        extraTagsPlaceholder: '输入后按回车',
        autoTags: '会自动添加「会议纪要」类型标签，以及项目、客户、部门标签。',
        updatesExisting: '这场会议之前已经归档过，再次归档会更新原来的文档，不会产生重复。',
        submit: '开始归档',
        success: '已归档到知识库',
        failed: '归档失败'
      },
      messages: {
        generateStarted: '已开始生成',
        generateFailed: '启动生成失败',
        confirmed: '已确认',
        confirmFailed: '确认失败',
        unconfirmed: '已撤回确认',
        unconfirmFailed: '撤回确认失败',
        saved: '已保存',
        saveFailed: '保存失败'
      }
    }
  }
}
