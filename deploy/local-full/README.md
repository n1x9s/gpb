# Локальный стенд без модели

Запуск из корня репозитория (Docker Desktop и Compose):

```sh
mkdir -p /private/tmp/gpb-local-full-postgres /private/tmp/gpb-local-full-files /private/tmp/gpb-local-full-worker-tmp
chmod 777 /private/tmp/gpb-local-full-files /private/tmp/gpb-local-full-worker-tmp
API_PORT=18089 FRONTEND_PORT=8094 docker compose -p gpb-local-full -f compose.yaml -f compose.local-full.yaml up -d --build
```

Открыть http://127.0.0.1:8094. Локальные учётные записи: `author / demo-author`, `reviewer / demo-reviewer`, `another / demo-another`. Все три могут создавать инициативы и, если назначены, рассматривать чужие. Docker-данные находятся в перечисленных временных каталогах хоста, сеть принадлежит проекту `gpb-local-full`. Команда остановки `docker compose -p gpb-local-full -f compose.yaml -f compose.local-full.yaml down` данные не удаляет. Временные каталоги могут быть очищены системой. Права 777 нужны только для локального тестового каталога и не подходят для реальных файлов.

Этот стенд включает режим ручного рассмотрения без AI. Предварительная достаточность Excel не является заключением об экономическом эффекте. Настройки модели должны оставаться пустыми. Используйте только синтетические данные и локальные тестовые учётные записи из `compose.yaml`. Корпоративный вход и эксплуатационная защита не настроены.
