'use strict';

function interfaceLanguage() {
    // При запуске из DSM язык сеанса важнее настроек браузера.
    const dsm = new URLSearchParams(location.search).get('lang');
    const preferred = dsm && dsm !== 'def' && dsm !== 'auto' ? dsm : navigator.language;
    return /^ru(s)?([-_]|$)/i.test(preferred) ? 'ru' : 'en';
}

const language = interfaceLanguage();
const locale = language === 'ru' ? 'ru-RU' : 'en-US';
const messages = {
    appTitle:['Task Manager','Диспетчер задач'],
    sections:['Sections','Разделы'],
    overview:['Overview','Обзор'],
    processes:['Processes','Процессы'],
    resources:['Resources','Ресурсы'],
    network:['Network','Сеть'],
    connecting:['Connecting','Подключение'],
    byteUnitSystem:['Units for sizes and byte rates','Единицы объёма и скорости в байтах'],
    mebibyte:['MiB','МиБ'],
    megabyte:['MB','МБ'],
    binaryHelp:['Binary units · 1 MiB = 1,048,576 bytes','Двоичные единицы · 1 МиБ = 1 048 576 байт'],
    decimalHelp:['Decimal units · 1 MB = 1,000,000 bytes','Десятичные единицы · 1 МБ = 1 000 000 байт'],
    intervalHelp:['Refresh interval for all Task Manager windows on this NAS','Интервал обновления для всех окон диспетчера задач на NAS'],
    refreshInterval:['Refresh interval','Интервал обновления'],
    ms250:['250 ms','250 мс'],
    ms500:['500 ms','500 мс'],
    sec1:['1 s','1 с'],
    sec2:['2 s','2 с'],
    sec5:['5 s','5 с'],
    sec15:['15 s','15 с'],
    sec30:['30 s','30 с'],
    min1:['1 min','1 мин'],
    min5:['5 min','5 мин'],
    min15:['15 min','15 мин'],
    hour1:['1 h','1 ч'],
    chartPeriod:['Chart time range','Период графиков'],
    pauseView:['Pause live view','Приостановить просмотр'],
    intervalError:['Could not change the refresh interval. Please try again.','Не удалось изменить интервал обновления. Повторите попытку.'],
    connectingService:['Connecting to the monitoring service…','Подключение к службе мониторинга…'],
    nasResources:['NAS resources','Ресурсы NAS'],
    allDisks:['← All HDDs','← Все HDD'],
    networkAdapters:['Network adapters','Сетевые адаптеры'],
    speedUnits:['Speed units','Единицы скорости'],
    bytesPerSecond:['B/s','Б/с'],
    bitsPerSecond:['bit/s','бит/с'],
    physicalPorts:['Physical ports','Физические порты'],
    virtualInterfaces:['Virtual interfaces','Виртуальные интерфейсы'],
    closeCharts:['Close charts','Закрыть графики'],
    endedProcesses:['Ended processes','Завершённые'],
    searchHint:['Name, PID or user','Имя, PID или пользователь'],
    searchProcess:['Find a process','Найти процесс'],
    processName:['Process name','Имя процесса'],
    user:['User','Пользователь'],
    cpu:['CPU','ЦП'],
    cpuShare:['Share of total CPU capacity','Доля всех логических процессоров'],
    memory:['Memory','Память'],
    rssHelp:['Resident set size (RSS)','Резидентная память (RSS)'],
    read:['Read','Чтение'],
    readHelp:['Bytes read from disk per second','Чтение с диска в секунду'],
    write:['Write','Запись'],
    writeHelp:['Bytes written to disk per second','Запись на диск в секунду'],
    receive:['Receive','Приём'],
    receiveHelp:['Network receive rate','Скорость приёма данных по сети'],
    send:['Send','Передача'],
    sendHelp:['Network send rate','Скорость передачи данных по сети'],
    threads:['Threads','Потоки'],
    state:['State','Состояние'],
    noProcesses:['No processes found','Процессы не найдены'],

    processor:['Processor','Процессор'],
    utilization:['Utilization','Загрузка'],
    overallCPU:['Overall utilization','Общая загрузка'],
    logicalCPUs:['Logical processors','Логических процессоров'],
    logicalCPU:['Logical processor','Логический процессор'],
    physicalMemory:['Physical memory','Физическая память'],
    occupied:['Used incl. cache','Занято с кэшем'],
    shortOccupied:['Used','Занято'],
    cache:['Cache','Кэш'],
    availableHelp:['Estimated RAM available for applications without swapping, including reclaimable cache.','Оценка памяти, доступной приложениям без подкачки, включая освобождаемый кэш.'],
    total:['Total','Всего'],
    used:['Used','Использовано'],
    available:['Available','Доступно'],
    swap:['Swap','Подкачка'],
    residentMemory:['Resident memory','Резидентная память'],
    of:['of','из'],
    disk:['Disk','Диск'],
    volume:['Volume','Том'],
    storage:['Disks and volumes','Диски и тома'],
    physicalDisks:['Physical HDDs','Физических HDD'],
    activity:['Activity','Активность'],
    averageActivity:['Average activity across all HDDs','Средняя активность всех HDD'],
    activeTime:['Active time','Доля активного времени'],
    free:['Free','Свободно'],
    throughput:['Throughput','Скорость'],
    iops:['Operations per second','Операций в секунду'],
    shortRead:['R','Чт.'],
    shortWrite:['W','Зап.'],
    totalTraffic:['Total traffic','Общий трафик'],
    portsTotal:['Sum of physical ports','Сумма по физическим портам'],
    disconnected:['Disconnected','Отключён'],
    enabled:['Enabled','Включён'],
    disabled:['Disabled','Выключен'],
    tcpOnly:['TCP only','только TCP'],
    networkLimits:['Shared sockets are excluded. Short connections may be missed.','Общие сокеты не учитываются. Короткие соединения могут пропускаться.'],

    running:['Running','Работает'],
    sleeping:['Sleeping','Ожидание'],
    waitingIO:['I/O wait','Ожидание I/O'],
    idle:['Idle','Простой'],
    zombie:['Zombie','Зомби'],
    stopped:['Stopped','Остановлен'],
    tracing:['Tracing stop','Отладка'],
    ended:['Ended','Завершён'],
    lastActive:['Last active','Последняя активность'],
    openCharts:['Open charts','Открыть графики'],
    history:['History','История'],
    paused:['Paused','Пауза'],
    resumeView:['Resume live view','Продолжить просмотр'],
    authError:['Sign in to DSM as an administrator and reopen Task Manager.','Войдите в DSM с правами администратора и откройте диспетчер задач заново.'],
    serviceError:['No data from the Task Manager service. Reconnecting…','Нет данных от службы диспетчера задач. Повторное подключение…'],
    offline:['Offline','Нет связи'],

    checkUpdates:['Check for updates','Проверить обновления'],
    checkingUpdates:['Checking for updates…','Проверяем обновления…'],
    updateCurrent:['Task Manager is up to date','Установлена последняя версия'],
    updateAvailable:['New version available','Доступна новая версия'],
    updateWarning:['Signature verified. Updating restarts the service and clears the last hour of measurements.','Подпись проверена. Обновление перезапустит службу и очистит историю замеров за последний час.'],
    installUpdate:['Update','Обновить'],
    updateInstalling:['Installing the update…','Устанавливаем обновление…'],
    updateDisabled:['In-app installation is disabled on this NAS.','Установка из приложения отключена на этом NAS.'],
    updateUnavailable:['Could not check for updates. Try again later.','Не удалось проверить обновления. Попробуйте позже.'],
    updateUnverified:['Could not verify the update. Installation blocked.','Не удалось проверить подлинность обновления. Установка заблокирована.'],
    updateFailed:['Could not install the update.','Не удалось установить обновление.'],
    updateUnknown:['Could not confirm the update. Check the installed version in Package Center.','Не удалось подтвердить обновление. Проверьте версию в Центре пакетов.'],
    updateIOFailed:['Update installed. To restore per-process statistics, run the following command as a DSM administrator over SSH.','Обновление установлено. Для восстановления статистики по процессам выполните команду по SSH от имени администратора DSM.'],
    openReleases:['GitHub release','Релиз на GitHub'],
    dismissUpdate:['Dismiss notification','Скрыть уведомление'],

    average:['Average over','Среднее за'],
    peak:['peak','пик'],
    upTo:['up to','до'],
    minute:['min','мин'],
    second:['s','с'],
    binaryBytes:[['B','KiB','MiB','GiB','TiB'],['Б','КиБ','МиБ','ГиБ','ТиБ']],
    decimalBytes:[['B','kB','MB','GB','TB'],['Б','кБ','МБ','ГБ','ТБ']],
    bitRates:[['bit/s','kbit/s','Mbit/s','Gbit/s'],['бит/с','Кбит/с','Мбит/с','Гбит/с']]
};
const labels = Object.fromEntries(Object.entries(messages).map(([key,pair]) => [key,pair[language === 'ru' ? 1 : 0]]));
document.documentElement.lang = language;
for (const node of document.querySelectorAll('[data-i18n]')) {
    node.textContent = labels[node.dataset.i18n];
}
for (const attribute of ['aria-label','placeholder','title']) {
    const source = 'data-i18n-' + attribute;
    for (const node of document.querySelectorAll('[' + source + ']')) {
        node.setAttribute(attribute,labels[node.getAttribute(source)]);
    }
}
window.addEventListener('languagechange',() => {
    if (interfaceLanguage() !== language) location.reload();
});
