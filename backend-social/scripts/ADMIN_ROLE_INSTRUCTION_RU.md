# 🔐 Как задать роль админа пользователю

## Простое объяснение

В вашей базе данных PostgreSQL:

### 📍 Где находится информация о ролях?

- **Таблица**: `users`
- **Столбец**: `role` 
- **Текущее значение**: обычно пустое или `'user'`
- **Нужное значение для админа**: `'admin'`

---

## 🎯 Как это сделать через TablePlus

### Шаг 1: Откройте TablePlus

1. Запустите TablePlus
2. Подключитесь к базе данных `tyriantrade`

### Шаг 2: Найдите пользователя

Выполните этот запрос, чтобы найти пользователя:

```sql
SELECT id, username, email, role 
FROM users 
WHERE email = 'trantienphuc@gmail.com';
```

### Шаг 3: Установите роль админа

Выполните этот запрос:

```sql
UPDATE users 
SET role = 'admin'
WHERE email = 'trantienphuc@gmail.com';
```

### Шаг 4: Проверьте результат

```sql
SELECT id, username, email, role 
FROM users 
WHERE email = 'trantienphuc@gmail.com';
```

Теперь в столбце `role` должно быть значение `admin`.

---

## 🖱️ Альтернатива: Прямое редактирование в TablePlus

1. Откройте таблицу `users` в TablePlus
2. Найдите строку с email `trantienphuc@gmail.com`
3. Двойной клик на ячейку в столбце `role`
4. Введите: `admin`
5. Нажмите Enter
6. Нажмите кнопку "Commit" (✓) вверху

---

## 📊 Структура таблицы users

```
users
├── id (UUID)
├── username (текст)
├── email (текст)
├── role (текст) ← ВОТ ЭТО ПОЛЕ!
├── verified (да/нет)
├── created_at (дата)
└── updated_at (дата)
```

---

## ✅ После установки роли

После того как вы установили `role = 'admin'`, пользователь с email `trantienphuc@gmail.com` станет администратором.

**Важно**: Если в вашем коде есть проверки на роль админа, они могут выглядеть так:

```go
if user.Role == "admin" {
    // Админские функции
}
```

---

## 🔍 Посмотреть всех админов

```sql
SELECT id, username, email, role 
FROM users 
WHERE role = 'admin';
```

---

## 📝 Примечания

- **Столбец**: `role` (без кавычек - это название столбца)
- **Значение**: `'admin'` (в кавычках - это текстовое значение)
- Регистр букв важен: используйте `'admin'` (маленькими буквами)
- Если поле было пустое (NULL), после UPDATE оно будет содержать `'admin'`

---

## ❓ Если TablePlus не работает

Используйте любой другой PostgreSQL клиент:
- pgAdmin
- DBeaver
- Postico (Mac)
- Или AWS Console → Lightsail → Query Editor

Просто выполните SQL запрос из Шага 3.
