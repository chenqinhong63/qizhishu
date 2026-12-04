export default {
  meeting: {
    title: 'Протоколы встреч',
    description:
      'Вставьте стенограмму встречи: ИИ составит протокол, задачи и риски. Проверьте и подтвердите результат, затем архивируйте его в базу знаний.',
    add: 'Новая встреча',
    searchPlaceholder: 'Поиск по названию встречи',
    status: {
      draft: 'Черновик',
      generating: 'Генерация',
      generated: 'Ожидает проверки',
      failed: 'Ошибка генерации',
      confirmed: 'Подтверждено',
      archived: 'В архиве'
    },
    archiveStatus: {
      not_archived: 'Не архивировано',
      archiving: 'Архивация',
      archived: 'В архиве',
      failed: 'Ошибка архивации'
    },
    filters: {
      status: 'Статус',
      archiveStatus: 'Архив',
      project: 'Проект',
      customer: 'Клиент',
      department: 'Отдел',
      dateRange: 'Дата встречи',
      dateFrom: 'С',
      dateTo: 'По',
      reset: 'Сбросить фильтры'
    },
    columns: {
      title: 'Встреча',
      date: 'Дата',
      dimensions: 'Проект / Клиент / Отдел',
      status: 'Статус',
      archive: 'Архив',
      actionItems: 'Задачи',
      risks: 'Риски',
      updatedAt: 'Обновлено',
      actions: 'Действия'
    },
    unassigned: 'Без исполнителя: {count}',
    list: {
      total: 'Встреч: {total}',
      empty: 'Встреч пока нет',
      emptyHint: 'Создайте встречу и вставьте стенограмму, чтобы получить протокол.',
      noMatch: 'Нет встреч, подходящих под фильтры'
    },
    actions: {
      open: 'Открыть',
      delete: 'Удалить'
    },
    deleteConfirm:
      'Удалить встречу «{title}»? Документ, уже архивированный в базу знаний, удалён не будет.',
    messages: {
      loadFailed: 'Не удалось загрузить список встреч',
      createFailed: 'Не удалось создать встречу'
    },
    create: {
      title: 'Новая встреча',
      fields: {
        title: 'Название встречи',
        date: 'Дата встречи',
        project: 'Проект',
        customer: 'Клиент',
        department: 'Отдел',
        participants: 'Участники',
        transcript: 'Стенограмма'
      },
      placeholders: {
        title: 'Например: еженедельная встреча по корпоративной версии',
        project: 'Необязательно',
        customer: 'Необязательно',
        department: 'Необязательно',
        participants: 'Введите имя и нажмите Enter',
        transcript:
          'Вставьте стенограмму сюда. Можно оставить поле пустым и добавить текст позже в рабочей области.'
      },
      transcriptCount: '{count} / {max}',
      importFile: 'Импортировать текстовый файл',
      importHint: 'Обычный текст (.txt, .md), не более {max} символов.',
      fileReadFailed: 'Не удалось прочитать файл',
      fileNotText: 'Можно импортировать только файлы .txt и .md',
      fileTooLong: 'Файл длиннее {max} символов',
      titleRequired: 'Введите название встречи',
      titleTooLong: 'Название — не более {max} символов',
      dimensionTooLong: 'Не более {max} символов',
      transcriptTooLong: 'Стенограмма — не более {max} символов',
      submit: 'Создать черновик'
    },
    workbench: {
      notFound: 'Эта встреча не существует или была удалена',
      loadFailed: 'Не удалось загрузить встречу',
      pendingNotice:
        'Рабочая область проверки (протокол, задачи, риски, подтверждение и архивация) появится на следующем шаге.',
      transcriptLength: 'Символов в стенограмме: {count}'
    }
  }
}
