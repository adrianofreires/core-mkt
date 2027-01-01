-- What a client reads about how to pay into an account, such as the number of the bank. A card receives nothing.
ALTER TABLE accounts ADD COLUMN how_to_pay TEXT NOT NULL DEFAULT '' CHECK (how_to_pay = '' OR kind <> 'card');
