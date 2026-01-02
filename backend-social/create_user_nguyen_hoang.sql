-- Create user: nguyenhoang@gmail.com
-- Password: 123456789 (will be hashed by bcrypt)

-- Note: You need to generate the bcrypt hash for password "123456789"
-- You can use online tools or run this in your backend:
-- hashedPassword, _ := bcrypt.GenerateFromPassword([]byte("123456789"), 12)

-- For reference, a bcrypt hash of "123456789" with cost 12 might look like:
-- $2a$12$abcdefghijklmnopqrstuvwxyz...

INSERT INTO users (
    id,
    email,
    username,
    password,
    display_name,
    first_name,
    last_name,
    role,
    is_email_verified,
    email_verified_at,
    avatar_url,
    header_url,
    followers_count,
    following_count,
    posts_count,
    private_account,
    allow_comments,
    is_profile_private,
    created_at,
    updated_at
) VALUES (
    gen_random_uuid(),
    'nguyenhoang@gmail.com',
    'nguyenhoang',
    '$2a$12$xI8qvF4N6h5vRjKLfZqUNuKpGzYwXs4PLACEHOLDER_HASH_HERE',  -- Replace with actual hash
    'Nguyen Hoang',
    'Nguyen',
    'Hoang',
    'user',
    true,
    NOW(),
    'https://d1xltpuqw8istm.cloudfront.net/defaults/default-avatar.png',
    'https://d1xltpuqw8istm.cloudfront.net/defaults/default-banner.jpg',
    0,
    0,
    0,
    false,
    true,
    false,
    NOW(),
    NOW()
)
ON CONFLICT (email) DO UPDATE SET
    password = EXCLUDED.password,
    username = EXCLUDED.username,
    is_email_verified = true,
    email_verified_at = NOW(),
    updated_at = NOW();
