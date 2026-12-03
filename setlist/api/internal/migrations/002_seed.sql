INSERT INTO events (id, slug, artist, city, starts_at, status, genre, voting_status, max_votes_per_user, allow_vote_change, checkin_visibility, checkin_retention_days) VALUES
('11111111-1111-4111-8111-000000000001','aurora-001','Aurora de Vidro','São Paulo','2026-12-18T20:00:00-03:00','confirmed','Indie eletrônico','open',1,false,'anonymous',30),
('11111111-1111-4111-8111-000000000002','mare-002','Maré Magnética','Rio de Janeiro','2027-01-09T19:30:00-03:00','soon','Rock alternativo','open',1,false,'anonymous',30),
('11111111-1111-4111-8111-000000000003','sol-003','Sol de Papel','Belo Horizonte','2027-02-14T20:00:00-03:00','confirmed','MPB experimental','open',1,false,'anonymous',30),
('11111111-1111-4111-8111-000000000004','bruma-004','Bruma Solar','Curitiba','2027-03-06T20:00:00-03:00','confirmed','Indie','open',1,false,'anonymous',30),
('11111111-1111-4111-8111-000000000005','pulso-005','Pulso de Cobre','Recife','2027-03-20T21:00:00-03:00','soon','Eletrônico','open',1,false,'anonymous',30),
('11111111-1111-4111-8111-000000000006','jardim-006','Jardim de Sal','Salvador','2027-04-11T19:00:00-03:00','confirmed','MPB','open',1,false,'anonymous',30),
('11111111-1111-4111-8111-000000000007','farol-007','Farol Lunar','Porto Alegre','2027-05-02T20:30:00-03:00','soon','Rock','open',1,false,'anonymous',30),
('11111111-1111-4111-8111-000000000008','linha-008','Linha de Fogo','Brasília','2027-05-22T20:00:00-03:00','confirmed','Alternativo','open',1,false,'anonymous',30)
ON CONFLICT (slug) DO NOTHING;

INSERT INTO songs (id, slug, title) VALUES
('22222222-2222-4222-8222-000000000101','luzes','Luzes de Outra Cidade'),('22222222-2222-4222-8222-000000000102','orbita','Órbita Lenta'),('22222222-2222-4222-8222-000000000103','neon','Neon no Horizonte'),
('22222222-2222-4222-8222-000000000104','sinal','Sinal Aberto'),('22222222-2222-4222-8222-000000000105','pulso','Pulso do Mar'),('22222222-2222-4222-8222-000000000106','amanha','Amanhã Elétrico'),
('22222222-2222-4222-8222-000000000107','casa','Casa de Vento'),('22222222-2222-4222-8222-000000000108','rua','Rua de Sol'),('22222222-2222-4222-8222-000000000109','passos','Passos de Papel'),
('22222222-2222-4222-8222-000000000110','vento','Vento Violeta'),('22222222-2222-4222-8222-000000000111','ponte','Ponte de Luz'),('22222222-2222-4222-8222-000000000112','claro','Quase Claro'),
('22222222-2222-4222-8222-000000000113','circuito','Circuito Aberto'),('22222222-2222-4222-8222-000000000114','faísca','Faísca Azul'),('22222222-2222-4222-8222-000000000115','noite','Noite Binária'),
('22222222-2222-4222-8222-000000000116','mar','Mar de Dentro'),('22222222-2222-4222-8222-000000000117','tarde','Tarde de Vidro'),('22222222-2222-4222-8222-000000000118','raiz','Raiz do Céu'),
('22222222-2222-4222-8222-000000000119','norte','Norte Invisível'),('22222222-2222-4222-8222-000000000120','chao','Chão de Estrelas'),('22222222-2222-4222-8222-000000000121','echo','Eco do Farol'),
('22222222-2222-4222-8222-000000000122','rota','Rota 08'),('22222222-2222-4222-8222-000000000123','pulso8','Oito Pulsares'),('22222222-2222-4222-8222-000000000124','leste','Leste em Chamas')
ON CONFLICT (slug) DO NOTHING;

INSERT INTO event_songs(event_id, song_id, display_order)
SELECT e.id, s.id, x.position FROM (VALUES
('aurora-001','luzes',0),('aurora-001','orbita',1),('aurora-001','neon',2),
('mare-002','sinal',0),('mare-002','pulso',1),('mare-002','amanha',2),
('sol-003','casa',0),('sol-003','rua',1),('sol-003','passos',2),
('bruma-004','vento',0),('bruma-004','ponte',1),('bruma-004','claro',2),
('pulso-005','circuito',0),('pulso-005','faísca',1),('pulso-005','noite',2),
('jardim-006','mar',0),('jardim-006','tarde',1),('jardim-006','raiz',2),
('farol-007','norte',0),('farol-007','chao',1),('farol-007','echo',2),
('linha-008','rota',0),('linha-008','pulso8',1),('linha-008','leste',2)
) AS x(event_slug, song_slug, position)
JOIN events e ON e.slug = x.event_slug
JOIN songs s ON s.slug = x.song_slug
ON CONFLICT (event_id, song_id) DO NOTHING;

INSERT INTO simulator_agents(id, label)
SELECT ('33333333-3333-4333-8333-' || lpad(n::text, 12, '0'))::uuid, 'demo-' || lpad(n::text, 2, '0')
FROM generate_series(1, 32) AS n
ON CONFLICT (label) DO NOTHING;
