-- Create user: nguyenhoang@gmail.com with password: 123456789
-- Generated: 2025-12-16
-- Bcrypt hash (cost 12): $2a$12$3KQE4vDz2jxQLoQ5udNVVud3V7AJmtdChoKzAe6K526N.9IcFX0uy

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
    '$2a$12$3KQE4vDz2jxQLoQ5udNVVud3V7AJmtdChoKzAe6K526N.9IcFX0uy',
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

-- Login credentials:
-- Email: nguyenhoang@gmail.com
-- Password: 123456789
