-- Grant admin role to trantienphuc@gmail.com
-- Created: 2025-12-16

-- Step 1: Check if user exists
SELECT 
    id, 
    username, 
    email, 
    role, 
    verified,
    created_at
FROM users 
WHERE email = 'trantienphuc@gmail.com';

-- Step 2: Update user role to admin
UPDATE users 
SET 
    role = 'admin',
    updated_at = NOW()
WHERE email = 'trantienphuc@gmail.com';

-- Step 3: Verify the update
SELECT 
    id, 
    username, 
    email, 
    role, 
    verified,
    created_at,
    updated_at
FROM users 
WHERE email = 'trantienphuc@gmail.com';

-- Step 4: Show all admin users
SELECT 
    id, 
    username, 
    email, 
    role,
    created_at
FROM users 
WHERE role = 'admin'
ORDER BY created_at;
